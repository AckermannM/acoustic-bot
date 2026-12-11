// Package downloads saves links to the Library with yt-dlp (PRD 4.5): one
// link becomes a Track, a playlist link a Library Playlist of its items,
// and the Stream that plays a Track made from the audio the Stream cache
// already holds. Everything yt-dlp does goes through the Egress picked for
// whoever asked (PRD 3.2). A link already in the Library, by its source
// URL, isn't downloaded again.
package downloads

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/blob"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/weblink"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// Why a link isn't saved. Their texts are fit to show whoever asked.
var (
	ErrLive        = errors.New("a live stream can't be saved to the Library: play it as a Stream instead")
	ErrNotAStream  = errors.New("what plays isn't a Stream from a link")
	ErrNotFromLink = errors.New("that Playlist wasn't downloaded from a link, so there is nothing to refresh it from")
	ErrNotAudio    = errors.New("that link has no audio acoustic-bot can read")
	ErrNoneSaved   = errors.New("none of that playlist's items could be downloaded")
	// ErrOff refuses to start a download while the downloading links
	// Feature switch is off. Callers answer with the switch's reason.
	ErrOff = errors.New("downloading links is off")
	// ErrMayNotCreatePlaylists refuses a playlist link to someone who may
	// not create Playlists, which it would become.
	ErrMayNotCreatePlaylists = errors.New("that's a playlist, and you may not create Playlists")
	// ErrMayNotEditPlaylist refuses a playlist link whose Playlist is in
	// the Library already, and which saving again would refresh, to
	// someone who may not edit it.
	ErrMayNotEditPlaylist = errors.New("that playlist is in the Library as a Playlist you may not edit, so it can't be refreshed")
	// ErrNotCached refuses to save a Stream whose audio the Stream cache
	// no longer holds: that would mean downloading it again.
	ErrNotCached = errors.New("the Stream cache no longer holds that Stream's audio; save its link with Play & save, or the yt chat command, instead")
)

// Store is what a Downloader needs from the database; *store.Store is one.
type Store interface {
	User(ctx context.Context, id int64) (store.User, error)
	CreateTrack(ctx context.Context, blob string, folder int64, meta store.TrackMeta, addedBy int64, now time.Time) (store.Track, error)
	TrackBySourceURL(ctx context.Context, link string) (store.Track, error)
	TrackOnBlobIn(ctx context.Context, blob string, folder int64) (store.Track, error)
	FolderNamed(ctx context.Context, parent int64, name string) (store.Folder, error)
	CreateFolder(ctx context.Context, name string, parent, by int64, now time.Time) (store.Folder, error)
	Playlist(ctx context.Context, id int64) (store.Playlist, error)
	PlaylistBySourceURL(ctx context.Context, link string) (store.Playlist, error)
	PlaylistTracks(ctx context.Context, id int64) ([]store.Track, error)
	CreateLinkPlaylist(ctx context.Context, name, sourceURL string, trackIDs []int64, by int64, now time.Time) (store.Playlist, error)
	AppendToPlaylist(ctx context.Context, id int64, trackIDs []int64) error
	LinkPlaylistMax(ctx context.Context) (int, error)
	activity.Recorder
}

// YTDLP runs yt-dlp; ytdlp.Program is one.
type YTDLP interface {
	Info(ctx context.Context, link, proxy string) (ytdlp.Info, error)
	Download(ctx context.Context, link, proxy, dst string) error
}

// Options configures a Downloader.
type Options struct {
	Store Store
	// Blobs is the Library's blob store.
	Blobs *blob.Store
	// Probe reads a downloaded file's tags and length; audio.Probe in
	// production.
	Probe  func(ctx context.Context, path string) (audio.Info, error)
	Router egress.Routes
	YTDLP  YTDLP
	// Cached returns the Stream cache's file with a link's audio, if it
	// has one; (*streams.Streamer).Cached in production.
	Cached func(link string) (string, bool)
	// Dir is where downloads land before they go into the blob store.
	Dir string
	// Features tells whether downloading links is on. It's asked before
	// every download starts, so switching it off stops a playlist between
	// items.
	Features feature.Check
	// Now is the clock; time.Now if nil.
	Now func() time.Time
	Log *slog.Logger
}

// Downloader saves links to the Library.
type Downloader struct {
	o Options
}

// New returns a Downloader.
func New(o Options) *Downloader {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Downloader{o: o}
}

// on returns ErrOff unless downloading links is on.
func (d *Downloader) on(ctx context.Context) error {
	on, err := d.o.Features.On(ctx, feature.Downloads)
	switch {
	case err != nil:
		return fmt.Errorf("read the downloading links Feature switch: %w", err)
	case !on:
		return ErrOff
	}
	return nil
}

// Result is what a download or refresh brought.
type Result struct {
	// Tracks are the link's Tracks in order, to play: the one Track, or
	// the Playlist's. A refresh gives those it added to the Playlist.
	Tracks []store.Track
	// Playlist is the Library Playlist of a playlist link, nil for one
	// video or if none of a playlist's items was saved.
	Playlist *store.Playlist
	// Added is how many of the Tracks are new to the Library.
	Added int
	// Failed is how many of a playlist's items couldn't be downloaded.
	Failed int
	// Stopped is how many of a playlist's items weren't started because
	// downloading links was switched off meanwhile.
	Stopped int
	// List is the playlist the link named besides its one item, which
	// wasn't expanded (ytdlp.Info.List); "" if none.
	List string
}

// Download saves what link holds to the Library for user, who must be a
// User: one Track, at the top of the Library; or for a playlist link its
// items up to the Host's cap, into a folder named after it, and a Library
// Playlist that keeps the link. A link already in the Library is not
// downloaded again; a playlist link already in it is refreshed. perms are
// user's: a new Playlist needs Playlists create, and refreshing one edit
// own or any on it.
func (d *Downloader) Download(ctx context.Context, link string, user int64, perms access.Set) (Result, error) {
	res, l, err := d.Look(ctx, link, user, perms)
	if err != nil || l == nil {
		return res, err
	}
	return d.SavePlaylist(ctx, l, user)
}

// Listing is a playlist link read but not saved yet.
type Listing struct {
	// Name and Items are the playlist's name and how many items it has.
	Name  string
	Items int
	// Count is how many of its items would be saved: up to the Host's
	// cap, those that can't be saved left out.
	Count int
	// Entries are the Count items that would be saved, in order.
	Entries []Entry

	info   ytdlp.Info
	source string
	// known is the Library Playlist from the link already, nil if none.
	known *store.Playlist
}

// Look is Download, but stops at a playlist: it gives the playlist's
// Listing, with nothing saved and no Egress held, so that whoever asked
// can confirm it first, then save it with BeginPlaylist and SaveItem (or
// SavePlaylist). A playlist the Library has already, by its link, is
// listed the same way: saving it fills in what its Playlist misses, as
// Refresh does. One item it carries on with, as Download does.
func (d *Downloader) Look(ctx context.Context, link string, user int64, perms access.Set) (Result, *Listing, error) {
	if !weblink.Valid(link) {
		return Result{}, nil, weblink.ErrNotALink
	}
	if user == 0 {
		return Result{}, nil, egress.ErrNotAUser
	}
	if err := d.on(ctx); err != nil {
		return Result{}, nil, err
	}
	t, p, err := d.known(ctx, link, user, perms)
	if t != nil || err != nil {
		return trackResult(t, false), nil, err
	}
	rt, err := d.o.Router.Route(ctx, egress.Job{User: user, URL: link})
	if err != nil {
		return Result{}, nil, err
	}
	progress.Tell(ctx, progress.Report{Phase: progress.Reading})
	info, err := d.o.YTDLP.Info(ctx, link, rt.Proxy())
	rt.Done(context.WithoutCancel(ctx))
	if err != nil {
		return Result{}, nil, err
	}
	source := info.Link()
	if source == "" {
		source = link
	}
	if source != link && p == nil {
		if t, p, err = d.known(ctx, source, user, perms); t != nil || err != nil {
			res := trackResult(t, false)
			res.List = info.List
			return res, nil, err
		}
	}
	if info.IsPlaylist() {
		if p == nil && !perms.Has(access.PlaylistsCreate) {
			return Result{}, nil, ErrMayNotCreatePlaylists
		}
		entries, err := d.entries(ctx, info)
		if err != nil {
			return Result{}, nil, err
		}
		if len(entries) == 0 {
			return Result{}, nil, ytdlp.ErrEmptyPlaylist
		}
		progress.Tell(ctx, progress.Report{Phase: progress.Reading, Playlist: info.Title, Items: len(info.Entries)})
		l := &Listing{Name: info.Title, Items: len(info.Entries), Count: len(entries), info: info, source: source, known: p}
		for _, e := range entries {
			m := meta(e)
			l.Entries = append(l.Entries, Entry{Link: e.Link(), Title: m.Title, Artist: m.Artist, Duration: m.Duration})
		}
		return Result{}, l, nil
	}
	switch {
	case info.Upcoming():
		return Result{}, nil, ytdlp.ErrNotStarted
	case info.Live():
		return Result{}, nil, ErrLive
	}
	dl, added, err := d.download(ctx, source, meta(info), 0, egress.Job{User: user}, user)
	if err != nil {
		return Result{}, nil, err
	}
	res := trackResult(&dl, added)
	res.List = info.List
	return res, nil, nil
}

// trackResult is the Result of saving the one Track t; empty if t is nil.
func trackResult(t *store.Track, added bool) Result {
	if t == nil {
		return Result{}
	}
	res := Result{Tracks: []store.Track{*t}}
	if added {
		res.Added = 1
	}
	return res
}

// known returns what the Library holds from link already, if anything:
// its Track, or its Playlist, if perms allow user to edit it.
func (d *Downloader) known(ctx context.Context, link string, user int64, perms access.Set) (*store.Track, *store.Playlist, error) {
	t, err := d.o.Store.TrackBySourceURL(ctx, link)
	if err == nil {
		return &t, nil, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, nil, err
	}
	p, err := d.o.Store.PlaylistBySourceURL(ctx, link)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if !perms.MayChange(access.PlaylistsEditOwn, access.PlaylistsEditAny, p.CreatedBy, user) {
		return nil, nil, ErrMayNotEditPlaylist
	}
	return nil, &p, nil
}

// Entry is one item of a playlist Listing that would be saved: its link,
// and the title, artist and length the listing gives it.
type Entry struct {
	Link   string
	Title  string
	Artist string
	// Duration is 0 if the listing doesn't say.
	Duration time.Duration
}

// PlaylistSave is a playlist save under way: the Library Playlist, made
// when it began, that SaveItem adds each saved item to.
type PlaylistSave struct {
	// Playlist is the Library Playlist as the save began: new and empty,
	// or the one the Library has from the link already.
	Playlist store.Playlist
	l        *Listing
	folder   int64
	user     int64

	mu sync.Mutex
	// in are the links of the Playlist's Tracks, which it doesn't take
	// again.
	in map[string]bool
	// edited says an item was added to a Playlist the Library had.
	edited bool
}

// BeginPlaylist starts saving the playlist Look read for user: it makes
// the folder named after it and its Library Playlist, empty, keeping the
// link; or takes the Playlist the Library has from the link already.
// SaveItem then saves its items, in any order, each added to the end of
// the Playlist as it is saved unless the Playlist has it already, so
// that a save that stops leaves a Playlist that saving again, or
// Refresh, can complete.
func (d *Downloader) BeginPlaylist(ctx context.Context, l *Listing, user int64) (*PlaylistSave, error) {
	if err := d.on(ctx); err != nil {
		return nil, err
	}
	s := &PlaylistSave{l: l, user: user, in: map[string]bool{}}
	if l.known != nil {
		have, err := d.o.Store.PlaylistTracks(ctx, l.known.ID)
		if err != nil {
			return nil, err
		}
		for _, t := range have {
			s.in[t.SourceURL] = true
		}
		if s.folder, err = d.folder(ctx, l.known.Name, user); err != nil {
			return nil, err
		}
		s.Playlist = *l.known
		return s, nil
	}
	name := store.CleanTag(l.info.Title)
	if name == "" {
		name = "Untitled playlist"
	}
	var err error
	if s.folder, err = d.folder(ctx, name, user); err != nil {
		return nil, err
	}
	if s.Playlist, err = d.o.Store.CreateLinkPlaylist(ctx, name, l.source, nil, user, d.o.Now()); err != nil {
		return nil, err
	}
	d.record(ctx, user, activity.PlaylistCreated, s.Playlist.Name)
	return s, nil
}

// SaveItem saves the i-th of the Entries of s's playlist, unless the
// Library has it already, and adds it to the end of the Playlist, unless
// the Playlist has it already. It returns the Track, and whether it is
// new to the Library. It refuses with ErrOff, starting nothing, once
// downloading links is off.
func (d *Downloader) SaveItem(ctx context.Context, s *PlaylistSave, i int) (store.Track, bool, error) {
	e := s.l.Entries[i]
	link := e.Link
	t, err := d.o.Store.TrackBySourceURL(ctx, link)
	added := false
	switch {
	case errors.Is(err, store.ErrNotFound):
		if err := d.on(ctx); err != nil {
			return store.Track{}, false, err
		}
		m := store.TrackMeta{Title: e.Title, Artist: e.Artist, Duration: e.Duration}
		t, added, err = d.download(ctx, link, m, s.folder, egress.Job{User: s.user}, s.user)
		if err != nil {
			return store.Track{}, false, err
		}
	case err != nil:
		return store.Track{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.in[link] {
		return t, added, nil
	}
	// Once saved, the Track joins the Playlist even if the save is
	// cancelled meanwhile, so that the two agree.
	ctx = context.WithoutCancel(ctx)
	if err := d.o.Store.AppendToPlaylist(ctx, s.Playlist.ID, []int64{t.ID}); err != nil {
		return store.Track{}, false, err
	}
	s.in[link] = true
	if s.l.known != nil && !s.edited {
		s.edited = true
		d.record(ctx, s.user, activity.PlaylistEdited, s.Playlist.Name)
	}
	return t, added, nil
}

// SavePlaylist saves the items of a playlist Look read for user, in
// order, as BeginPlaylist and SaveItem do, and returns once it is done.
// Items that fail are skipped; once downloading links is off, it starts
// no more. If none could be saved, it refuses with ErrNoneSaved, and the
// Playlist stays, empty.
func (d *Downloader) SavePlaylist(ctx context.Context, l *Listing, user int64) (Result, error) {
	s, err := d.BeginPlaylist(ctx, l, user)
	if err != nil {
		return Result{}, err
	}
	var res Result
	for i := range l.Entries {
		if ctx.Err() != nil {
			res.Failed++
			continue
		}
		t, added, err := d.SaveItem(ctx, s, i)
		switch {
		case errors.Is(err, ErrOff):
			res.Stopped++
			continue
		case err != nil:
			d.o.Log.Info("a playlist item wasn't downloaded", "url", l.Entries[i].Link, "err", err)
			res.Failed++
			continue
		}
		res.Tracks = append(res.Tracks, t)
		if added {
			res.Added++
		}
	}
	if len(res.Tracks) == 0 && res.Stopped == 0 {
		return Result{}, ErrNoneSaved
	}
	p, err := d.o.Store.Playlist(context.WithoutCancel(ctx), s.Playlist.ID)
	if err != nil {
		return Result{}, err
	}
	res.Playlist = &p
	return res, nil
}

// entries returns a playlist's items that can be saved, up to the Host's
// cap.
func (d *Downloader) entries(ctx context.Context, info ytdlp.Info) ([]ytdlp.Info, error) {
	limit, err := d.o.Store.LinkPlaylistMax(ctx)
	if err != nil {
		return nil, err
	}
	var out []ytdlp.Info
	for _, e := range info.Entries {
		if len(out) == limit {
			break
		}
		if e.Link() == "" || e.Upcoming() || e.Live() {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// items saves a playlist's entries into folder, one job each, and skips
// those that fail. Once downloading links is off, it starts no more.
func (d *Downloader) items(ctx context.Context, entries []ytdlp.Info, folder int64, job egress.Job, by int64) Result {
	var res Result
	for _, e := range entries {
		if ctx.Err() != nil {
			res.Failed++
			continue
		}
		link := e.Link()
		t, err := d.o.Store.TrackBySourceURL(ctx, link)
		if err == nil {
			res.Tracks = append(res.Tracks, t)
			continue
		}
		var added bool
		if errors.Is(err, store.ErrNotFound) {
			if err := d.on(ctx); err != nil {
				if !errors.Is(err, ErrOff) {
					d.o.Log.Warn("a playlist item wasn't started", "url", link, "err", err)
				}
				res.Stopped++
				continue
			}
			t, added, err = d.download(ctx, link, meta(e), folder, job, by)
		}
		if err != nil {
			d.o.Log.Info("a playlist item wasn't downloaded", "url", link, "err", err)
			res.Failed++
			continue
		}
		res.Tracks = append(res.Tracks, t)
		if added {
			res.Added++
		}
	}
	return res
}

// Refresh fetches the items of the Playlist's link that it doesn't hold
// yet, up to the Host's cap, and adds them to its end. It goes through
// user's Egress or, for a refresh nobody asked for (user 0), that of
// whoever downloaded the Playlist. There is no automatic refresh.
func (d *Downloader) Refresh(ctx context.Context, id, user int64) (Result, error) {
	if err := d.on(ctx); err != nil {
		return Result{}, err
	}
	p, err := d.o.Store.Playlist(ctx, id)
	if err != nil {
		return Result{}, err
	}
	return d.refresh(ctx, p, user)
}

func (d *Downloader) refresh(ctx context.Context, p store.Playlist, user int64) (Result, error) {
	if p.SourceURL == "" {
		return Result{}, ErrNotFromLink
	}
	job, by := egress.Job{User: user}, user
	if user == 0 {
		job, by = egress.Job{Origin: p.CreatedBy}, p.CreatedBy
	}
	rt, err := d.o.Router.Route(ctx, egress.Job{User: job.User, Origin: job.Origin, URL: p.SourceURL})
	if err != nil {
		return Result{}, err
	}
	info, err := d.o.YTDLP.Info(ctx, p.SourceURL, rt.Proxy())
	rt.Done(context.WithoutCancel(ctx))
	if err != nil {
		return Result{}, err
	}
	entries, err := d.entries(ctx, info)
	if err != nil {
		return Result{}, err
	}
	have, err := d.o.Store.PlaylistTracks(ctx, p.ID)
	if err != nil {
		return Result{}, err
	}
	in := map[string]bool{}
	for _, t := range have {
		in[t.SourceURL] = true
	}
	var fresh []ytdlp.Info
	for _, e := range entries {
		if !in[e.Link()] {
			in[e.Link()] = true
			fresh = append(fresh, e)
		}
	}
	res := Result{Playlist: &p}
	if len(fresh) == 0 {
		return res, nil
	}
	folder, err := d.folder(ctx, p.Name, by)
	if err != nil {
		return Result{}, err
	}
	res = d.items(ctx, fresh, folder, job, by)
	if len(res.Tracks) > 0 {
		ids := make([]int64, len(res.Tracks))
		for i, t := range res.Tracks {
			ids[i] = t.ID
		}
		if err := d.o.Store.AppendToPlaylist(ctx, p.ID, ids); err != nil {
			return Result{}, err
		}
		d.record(ctx, by, activity.PlaylistEdited, p.Name)
	}
	if p, err = d.o.Store.Playlist(ctx, p.ID); err != nil {
		return Result{}, err
	}
	res.Playlist = &p
	return res, nil
}

// SaveStream saves the Stream t, which plays now, to the Library for
// user, from the audio the Stream cache holds, without downloading it
// again: if the cache no longer has it, it refuses with ErrNotCached. It
// returns the Track, and whether it is new: a Stream
// whose link is in the Library already gives that Track.
func (d *Downloader) SaveStream(ctx context.Context, t instance.Track, user int64) (store.Track, bool, error) {
	switch {
	case !t.Stream:
		return store.Track{}, false, ErrNotAStream
	case t.Live:
		return store.Track{}, false, ErrLive
	case user == 0:
		return store.Track{}, false, egress.ErrNotAUser
	}
	if err := d.on(ctx); err != nil {
		return store.Track{}, false, err
	}
	if tr, err := d.o.Store.TrackBySourceURL(ctx, t.URL); err == nil {
		return tr, false, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.Track{}, false, err
	}
	m := store.TrackMeta{Title: store.CleanTag(t.Title), Artist: store.CleanTag(t.Artist), Duration: t.Duration}
	path, ok := d.o.Cached(t.URL)
	if !ok {
		return store.Track{}, false, ErrNotCached
	}
	m.SourceURL = t.URL
	return d.add(ctx, path, m, 0, user)
}

// meta is the metadata yt-dlp gives an item.
func meta(info ytdlp.Info) store.TrackMeta {
	return store.TrackMeta{Title: store.CleanTag(info.Title), Artist: store.CleanTag(info.Artist()), Duration: info.Duration()}
}

// download downloads link's audio through a Route for job and adds it to
// folder as a Track with metadata m, added by by.
func (d *Downloader) download(ctx context.Context, link string, m store.TrackMeta, folder int64, job egress.Job, by int64) (store.Track, bool, error) {
	job.URL = link
	rt, err := d.o.Router.Route(ctx, job)
	if err != nil {
		return store.Track{}, false, err
	}
	defer rt.Done(context.WithoutCancel(ctx))
	item := m.Title
	if item == "" {
		item = link
	}
	progress.Tell(ctx, progress.Report{Phase: progress.Fetching, Item: item})
	if err := os.MkdirAll(d.o.Dir, 0o700); err != nil {
		return store.Track{}, false, err
	}
	f, err := os.CreateTemp(d.o.Dir, "download-")
	if err != nil {
		return store.Track{}, false, err
	}
	tmp := f.Name()
	f.Close()
	defer os.Remove(tmp)
	if err := d.o.YTDLP.Download(ctx, link, rt.Proxy(), tmp); err != nil {
		return store.Track{}, false, err
	}
	m.SourceURL = link
	return d.add(ctx, tmp, m, folder, by)
}

// add puts the audio file at path into the blob store, as a copy, and adds
// a Track on it to folder, unless one from the same link or, in that
// folder, on the same blob is there already. The file's tags fill in
// what m lacks.
func (d *Downloader) add(ctx context.Context, path string, m store.TrackMeta, folder, by int64) (store.Track, bool, error) {
	info, err := d.o.Probe(ctx, path)
	if errors.Is(err, audio.ErrNotAudio) {
		return store.Track{}, false, ErrNotAudio
	}
	if err != nil {
		return store.Track{}, false, fmt.Errorf("probe the download: %w", err)
	}
	if m.Title == "" {
		m.Title = store.CleanTag(info.Title)
	}
	if m.Title == "" {
		m.Title = m.SourceURL
	}
	if m.Artist == "" {
		m.Artist = store.CleanTag(info.Artist)
	}
	m.Album = store.CleanTag(info.Album)
	if info.Duration > 0 {
		m.Duration = info.Duration
	}
	m.HasCover = info.HasCover
	f, err := os.Open(path)
	if err != nil {
		return store.Track{}, false, err
	}
	staged, err := d.o.Blobs.Stage(f)
	f.Close()
	if err != nil {
		return store.Track{}, false, err
	}
	d.o.Blobs.Lock()
	t, added, err := d.commit(ctx, staged, m, folder, by)
	d.o.Blobs.Unlock()
	if err != nil {
		return store.Track{}, false, err
	}
	if added {
		d.record(ctx, by, activity.TrackAdded, instance.NewTrack(t, "").Name())
	}
	return t, added, nil
}

// commit adds the Track on staged, with the blob store locked.
func (d *Downloader) commit(ctx context.Context, staged *blob.Staged, m store.TrackMeta, folder, by int64) (store.Track, bool, error) {
	// A download of the same link may have finished meanwhile.
	t, err := d.o.Store.TrackBySourceURL(ctx, m.SourceURL)
	if err == nil {
		staged.Discard()
		return t, false, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		staged.Discard()
		return store.Track{}, false, err
	}
	t, err = d.o.Store.TrackOnBlobIn(ctx, staged.Hash, folder)
	if err == nil {
		staged.Discard()
		return t, false, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		staged.Discard()
		return store.Track{}, false, err
	}
	if err := staged.Commit(); err != nil {
		staged.Discard()
		return store.Track{}, false, err
	}
	t, err = d.o.Store.CreateTrack(ctx, staged.Hash, folder, m, by, d.o.Now())
	if err != nil {
		return store.Track{}, false, err
	}
	return t, true, nil
}

// folder returns the folder named name at the top of the Library,
// creating it for by if need be.
func (d *Downloader) folder(ctx context.Context, name string, by int64) (int64, error) {
	f, err := d.o.Store.FolderNamed(ctx, 0, name)
	if err == nil {
		return f.ID, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return 0, err
	}
	f, err = d.o.Store.CreateFolder(ctx, name, 0, by, d.o.Now())
	if errors.Is(err, store.ErrFolderNameTaken) {
		f, err = d.o.Store.FolderNamed(ctx, 0, name)
	}
	if err != nil {
		return 0, err
	}
	d.record(ctx, by, activity.FolderCreated, f.Name)
	return f.ID, nil
}

// record logs what by did in the activity log.
func (d *Downloader) record(ctx context.Context, by int64, action activity.Action, subject string) {
	e := activity.Entry{At: d.o.Now(), UserID: by, Action: action, Subject: subject}
	if by != 0 {
		if u, err := d.o.Store.User(ctx, by); err == nil {
			e.Actor = u.Username
		}
	}
	activity.Record(ctx, d.o.Store, d.o.Log, e)
}
