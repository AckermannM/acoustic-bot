package downloads_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/blob"
	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/weblink"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// router is a fake Router: a job leaves through the Egress of its User,
// or else its Origin, "socks5://egress-<id>". Jobs nobody asked for are
// refused, as egress.Router refuses them.
type router struct {
	mu   sync.Mutex
	jobs []egress.Job
	open int
}

type route struct {
	r     *router
	proxy string
	once  sync.Once
}

func (r *route) Proxy() string { return r.proxy }

func (r *route) Done(context.Context) {
	r.once.Do(func() {
		r.r.mu.Lock()
		r.r.open--
		r.r.mu.Unlock()
	})
}

func (r *router) Route(_ context.Context, j egress.Job) (egress.Exit, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	who := j.User
	if who == 0 {
		who = j.Origin
	}
	if who == 0 {
		return nil, egress.ErrNotAUser
	}
	r.jobs = append(r.jobs, j)
	r.open++
	return &route{r: r, proxy: fmt.Sprintf("socks5://egress-%d", who)}, nil
}

func (r *router) stillOpen() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.open
}

// tube is a fake yt-dlp: it knows some links and records every run with
// the proxy it went through. A download writes "audio of <link>".
type tube struct {
	mu    sync.Mutex
	infos map[string]ytdlp.Info
	// runs are "info|download <link> via <proxy>".
	runs []string
	// broken are links whose download fails.
	broken map[string]bool
	// during, if set, runs while a link downloads.
	during func(link string)
}

func (y *tube) record(what, link, proxy string) {
	y.mu.Lock()
	defer y.mu.Unlock()
	y.runs = append(y.runs, what+" "+link+" via "+proxy)
}

func (y *tube) got() []string {
	y.mu.Lock()
	defer y.mu.Unlock()
	return slices.Clone(y.runs)
}

func (y *tube) downloads() []string {
	var out []string
	for _, r := range y.got() {
		if strings.HasPrefix(r, "download ") {
			out = append(out, r)
		}
	}
	return out
}

func (y *tube) Info(_ context.Context, link, proxy string) (ytdlp.Info, error) {
	y.record("info", link, proxy)
	y.mu.Lock()
	defer y.mu.Unlock()
	info, ok := y.infos[link]
	if !ok {
		return ytdlp.Info{}, errors.New("Unsupported URL: " + link)
	}
	return info, nil
}

func (y *tube) Download(_ context.Context, link, proxy, dst string) error {
	y.record("download", link, proxy)
	if y.during != nil {
		y.during(link)
	}
	if y.broken[link] {
		return errors.New("Video unavailable")
	}
	return os.WriteFile(dst, []byte("audio of "+link), 0o600)
}

func (y *tube) Pipe(context.Context, string, string) (io.ReadCloser, error) {
	return nil, errors.New("not for downloads")
}

// probe stands in for ffprobe: every file is 3 minutes of audio without
// tags, unless it starts with "not audio".
func probe(_ context.Context, path string) (audio.Info, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return audio.Info{}, err
	}
	if strings.HasPrefix(string(b), "not audio") {
		return audio.Info{}, audio.ErrNotAudio
	}
	return audio.Info{Duration: 3 * time.Minute}, nil
}

const (
	song         = "https://www.youtube.com/watch?v=song"
	shortURL     = "https://youtu.be/song"
	live         = "https://www.youtube.com/watch?v=live"
	playlistLink = "https://www.youtube.com/playlist?list=playlistLink"
)

type fixture struct {
	d      *downloads.Downloader
	db     *store.Store
	blobs  *blob.Store
	router *router
	tube   *tube
	// cached are the Stream cache's files, by link.
	cached map[string]string
	user   store.User
	// off turns downloading links off.
	off atomic.Bool
}

func item(i int) ytdlp.Info {
	return ytdlp.Info{URL: fmt.Sprintf("https://www.youtube.com/watch?v=%d", i), Title: fmt.Sprintf("Item %d", i), Uploader: "Band", Seconds: 60}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(t.Context(), filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	blobs, err := blob.Open(filepath.Join(dir, "blobs"), filepath.Join(dir, "staging"))
	if err != nil {
		t.Fatal(err)
	}
	user, err := db.CreateUser(t.Context(), "curator", "h", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]ytdlp.Info, 5)
	for i := range entries {
		entries[i] = item(i)
	}
	f := &fixture{
		db:     db,
		blobs:  blobs,
		router: &router{},
		cached: map[string]string{},
		user:   user,
		tube: &tube{
			infos: map[string]ytdlp.Info{
				song:         {Type: "video", Title: "Song", ArtistName: "Artist", Seconds: 215, WebpageURL: song},
				shortURL:     {Type: "video", Title: "Song", ArtistName: "Artist", Seconds: 215, WebpageURL: song},
				live:         {Type: "video", Title: "Radio", IsLive: true, WebpageURL: live},
				playlistLink: {Type: "playlist", Title: "Road trip", WebpageURL: playlistLink, Entries: entries},
			},
			broken: map[string]bool{},
		},
	}
	f.d = downloads.New(downloads.Options{
		Store:  db,
		Blobs:  blobs,
		Probe:  probe,
		Router: f.router,
		YTDLP:  f.tube,
		Cached: func(link string) (string, bool) {
			p, ok := f.cached[link]
			return p, ok
		},
		Dir:      filepath.Join(dir, "downloads"),
		Features: func(context.Context, feature.ID) (bool, error) { return !f.off.Load(), nil },
	})
	return f
}

func (f *fixture) content(t *testing.T, tr store.Track) string {
	t.Helper()
	p, err := f.blobs.Path(tr.Blob)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (f *fixture) actions(t *testing.T) []string {
	t.Helper()
	entries, err := f.db.Activity(t.Context(), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		out = append(out, fmt.Sprintf("%s %s %s", e.Actor, e.Action, e.Subject))
	}
	return out
}

func TestALinkIsDownloadedIntoTheLibraryThroughTheRequestersEgress(t *testing.T) {
	f := newFixture(t)
	res, err := f.d.Download(t.Context(), song, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tracks) != 1 || res.Added != 1 || res.Playlist != nil {
		t.Fatalf("result = %+v, want one new Track", res)
	}
	tr := res.Tracks[0]
	if tr.Title != "Song" || tr.Artist != "Artist" || tr.Duration != 3*time.Minute || tr.SourceURL != song ||
		tr.AddedBy != f.user.ID || tr.Folder != 0 {
		t.Errorf("Track = %+v", tr)
	}
	if got := f.content(t, tr); got != "audio of "+song {
		t.Errorf("blob holds %q", got)
	}
	want := []string{"info " + song + " via socks5://egress-1", "download " + song + " via socks5://egress-1"}
	if got := f.tube.got(); !slices.Equal(got, want) {
		t.Errorf("yt-dlp runs = %q, want %q", got, want)
	}
	if n := f.router.stillOpen(); n != 0 {
		t.Errorf("%d Routes weren't Done", n)
	}
	if got := f.actions(t); !slices.Equal(got, []string{"curator " + string(activity.TrackAdded) + " Artist – Song"}) {
		t.Errorf("activity = %q", got)
	}
	tracks, _ := f.db.Tracks(t.Context())
	if len(tracks) != 1 {
		t.Errorf("Library has %d Tracks, want 1", len(tracks))
	}
}

func TestALinkAlreadyInTheLibraryIsNotDownloadedAgain(t *testing.T) {
	f := newFixture(t)
	first, err := f.d.Download(t.Context(), song, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{song, shortURL} {
		res, err := f.d.Download(t.Context(), link, f.user.ID, curator)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Tracks) != 1 || res.Tracks[0].ID != first.Tracks[0].ID || res.Added != 0 {
			t.Errorf("%s: result = %+v, want the Track already there", link, res)
		}
	}
	if got := f.tube.downloads(); len(got) != 1 {
		t.Errorf("downloads = %q, want only the first", got)
	}
	// The same link isn't even looked up again.
	if got := f.tube.got(); slices.Contains(got[2:], "info "+song+" via socks5://egress-1") {
		t.Errorf("yt-dlp runs = %q, want no second lookup of a link in the Library", got)
	}
	tracks, _ := f.db.Tracks(t.Context())
	if len(tracks) != 1 {
		t.Errorf("Library has %d Tracks, want 1", len(tracks))
	}
}

func TestALiveStreamCantBeSavedToTheLibrary(t *testing.T) {
	f := newFixture(t)
	if _, err := f.d.Download(t.Context(), live, f.user.ID, curator); !errors.Is(err, downloads.ErrLive) {
		t.Errorf("err = %v, want ErrLive", err)
	}
	if got := f.tube.downloads(); len(got) != 0 {
		t.Errorf("downloads = %q", got)
	}
}

func TestOnlyWebLinksAreDownloaded(t *testing.T) {
	f := newFixture(t)
	for _, link := range []string{"ytsearch:song", "/etc/passwd", "file:///etc/passwd"} {
		if _, err := f.d.Download(t.Context(), link, f.user.ID, curator); !errors.Is(err, weblink.ErrNotALink) {
			t.Errorf("%s: err = %v, want ErrNotALink", link, err)
		}
	}
	if got := f.tube.got(); len(got) != 0 {
		t.Errorf("yt-dlp ran: %q", got)
	}
}

func TestLookingAtAPlaylistLinkSavesNothingUntilItIsSaved(t *testing.T) {
	f := newFixture(t)
	if err := f.db.SetLinkPlaylistMax(t.Context(), 3); err != nil {
		t.Fatal(err)
	}
	res, l, err := f.d.Look(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	if l == nil || l.Name != "Road trip" || l.Items != 5 || l.Count != 3 || len(res.Tracks) != 0 {
		t.Fatalf("Look = %+v, %+v; want Road trip's listing, 5 items, 3 to save, and nothing saved", res, l)
	}
	if d := f.tube.downloads(); len(d) != 0 {
		t.Errorf("downloaded %q before it was saved", d)
	}
	if n := f.router.stillOpen(); n != 0 {
		t.Errorf("%d Routes held by the listing", n)
	}
	res, err = f.d.SavePlaylist(t.Context(), l, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Playlist == nil || res.Playlist.Length != 3 || res.Playlist.SourceURL != playlistLink {
		t.Errorf("result = %+v, want the Playlist of 3 from the link", res)
	}
}

func TestAPlaylistLinkDownloadsItsItemsUpToTheCapIntoALibraryPlaylist(t *testing.T) {
	f := newFixture(t)
	if err := f.db.SetLinkPlaylistMax(t.Context(), 3); err != nil {
		t.Fatal(err)
	}
	res, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	if res.Playlist == nil {
		t.Fatalf("result = %+v, want a Playlist", res)
	}
	p := *res.Playlist
	if p.Name != "Road trip" || p.SourceURL != playlistLink || p.Length != 3 || p.CreatedBy != f.user.ID {
		t.Errorf("Playlist = %+v", p)
	}
	if len(res.Tracks) != 3 || res.Added != 3 {
		t.Fatalf("result = %+v, want 3 new Tracks", res)
	}
	folder, err := f.db.FolderNamed(t.Context(), 0, "Road trip")
	if err != nil {
		t.Fatalf("no folder named after the playlist: %v", err)
	}
	for i, tr := range res.Tracks {
		link := item(i).URL
		if tr.Title != fmt.Sprintf("Item %d", i) || tr.Artist != "Band" || tr.SourceURL != link || tr.Folder != folder.ID {
			t.Errorf("Track %d = %+v", i, tr)
		}
	}
	tracks, _ := f.db.PlaylistTracks(t.Context(), p.ID)
	if len(tracks) != 3 || tracks[0].ID != res.Tracks[0].ID || tracks[2].ID != res.Tracks[2].ID {
		t.Errorf("Playlist Tracks = %+v", tracks)
	}
	// Every item is fetched on its own, through the requester's Egress.
	for _, r := range f.tube.got() {
		if !strings.HasSuffix(r, "via socks5://egress-1") {
			t.Errorf("run %q left another way", r)
		}
	}
	if n := f.router.stillOpen(); n != 0 {
		t.Errorf("%d Routes weren't Done", n)
	}
}

func TestASaveSaysWhatItReadsAndFetches(t *testing.T) {
	f := newFixture(t)
	if err := f.db.SetLinkPlaylistMax(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	var got []string
	ctx := progress.With(t.Context(), func(r progress.Report) {
		got = append(got, fmt.Sprintf("%s %s %d %s", r.Phase, r.Name, r.Items, r.Item))
	})
	if _, err := f.d.Download(ctx, playlistLink, f.user.ID, curator); err != nil {
		t.Fatal(err)
	}
	want := []string{"reading  0 ", "reading Road trip 5 ", "fetching  0 Item 0", "fetching  0 Item 1"}
	if !slices.Equal(got, want) {
		t.Errorf("reports = %q, want %q", got, want)
	}
}

func TestAPlaylistItemThatFailsIsSkipped(t *testing.T) {
	f := newFixture(t)
	f.tube.broken[item(1).URL] = true
	res, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	if res.Failed != 1 || len(res.Tracks) != 4 || res.Playlist.Length != 4 {
		t.Errorf("result = %+v, want 4 Tracks and 1 failure", res)
	}
}

func TestAPlaylistItemAlreadyInTheLibraryIsReused(t *testing.T) {
	f := newFixture(t)
	f.tube.infos[item(2).URL] = ytdlp.Info{Type: "video", Title: "Item 2", WebpageURL: item(2).URL}
	single, err := f.d.Download(t.Context(), item(2).URL, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 4 || res.Tracks[2].ID != single.Tracks[0].ID {
		t.Errorf("result = %+v, want item 2 to be the Track already there", res)
	}
	if got := f.tube.downloads(); len(got) != 5 {
		t.Errorf("downloads = %q, want 5: the single, then the 4 others", got)
	}
}

func TestRefreshFetchesOnlyTheNewItemsOfAPlaylist(t *testing.T) {
	f := newFixture(t)
	res, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	p := res.Playlist
	before := len(f.tube.downloads())
	listInfo := f.tube.infos[playlistLink]
	listInfo.Entries = append([]ytdlp.Info{item(7)}, listInfo.Entries...)
	f.tube.mu.Lock()
	f.tube.infos[playlistLink] = listInfo
	f.tube.mu.Unlock()

	other, err := f.db.CreateUser(t.Context(), "dj", "h", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ref, err := f.d.Refresh(t.Context(), p.ID, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ref.Added != 1 || len(ref.Tracks) != 1 || ref.Tracks[0].SourceURL != item(7).URL || ref.Playlist.Length != 6 {
		t.Errorf("refresh = %+v, want item 7 appended", ref)
	}
	got := f.tube.downloads()[before:]
	if want := []string{"download " + item(7).URL + " via socks5://egress-2"}; !slices.Equal(got, want) {
		t.Errorf("refresh downloaded %q, want %q through the refresher's Egress", got, want)
	}
	tracks, _ := f.db.PlaylistTracks(t.Context(), p.ID)
	if last := tracks[len(tracks)-1]; last.SourceURL != item(7).URL {
		t.Errorf("last Track = %+v, want the new item at the end", last)
	}

	// Nothing new: nothing is downloaded.
	again, err := f.d.Refresh(t.Context(), p.ID, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Added != 0 || again.Playlist.Length != 6 {
		t.Errorf("second refresh = %+v, want nothing new", again)
	}
}

func TestARefreshNobodyAskedForUsesTheEgressOfWhoeverDownloadedThePlaylist(t *testing.T) {
	f := newFixture(t)
	res, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.Refresh(t.Context(), res.Playlist.ID, 0); err != nil {
		t.Fatal(err)
	}
	f.router.mu.Lock()
	last := f.router.jobs[len(f.router.jobs)-1]
	f.router.mu.Unlock()
	if last.User != 0 || last.Origin != f.user.ID {
		t.Errorf("job = %+v, want Origin %d and no User", last, f.user.ID)
	}
}

func TestDownloadingAPlaylistAgainRefreshesTheOneAlreadyThere(t *testing.T) {
	f := newFixture(t)
	first, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	if again.Playlist.ID != first.Playlist.ID || again.Added != 0 || len(again.Tracks) != 5 {
		t.Errorf("result = %+v, want the Playlist already there with all its Tracks", again)
	}
	all, _ := f.db.Playlists(t.Context())
	if len(all) != 1 {
		t.Errorf("%d Playlists, want 1", len(all))
	}
}

func TestOnlyAPlaylistFromALinkRefreshes(t *testing.T) {
	f := newFixture(t)
	p, err := f.db.CreatePlaylist(t.Context(), "By hand", nil, f.user.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.Refresh(t.Context(), p.ID, f.user.ID); !errors.Is(err, downloads.ErrNotFromLink) {
		t.Errorf("err = %v, want ErrNotFromLink", err)
	}
}

func TestTheStreamThatPlaysIsSavedFromTheCacheWithoutDownloadingAgain(t *testing.T) {
	f := newFixture(t)
	cachedFile := filepath.Join(t.TempDir(), "cached")
	if err := os.WriteFile(cachedFile, []byte("cached audio of "+song), 0o600); err != nil {
		t.Fatal(err)
	}
	f.cached[song] = cachedFile
	playing := instance.Track{Stream: true, Title: "Song", Artist: "Artist", URL: song, Requester: 99}

	tr, added, err := f.d.SaveStream(t.Context(), playing, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !added || tr.Title != "Song" || tr.Artist != "Artist" || tr.SourceURL != song || tr.AddedBy != f.user.ID {
		t.Errorf("Track = %+v, added = %v", tr, added)
	}
	if got := f.content(t, tr); got != "cached audio of "+song {
		t.Errorf("blob holds %q, want the cached audio", got)
	}
	if got := f.tube.got(); len(got) != 0 {
		t.Errorf("yt-dlp ran: %q", got)
	}
	if _, err := os.Stat(cachedFile); err != nil {
		t.Errorf("the cached file is gone: %v", err)
	}

	again, added, err := f.d.SaveStream(t.Context(), playing, f.user.ID)
	if err != nil || added || again.ID != tr.ID {
		t.Errorf("saving again = %+v, %v, %v, want the Track already there", again, added, err)
	}
}

func TestOnlyAStreamThatIsntLiveCanBeSaved(t *testing.T) {
	f := newFixture(t)
	if _, _, err := f.d.SaveStream(t.Context(), instance.Track{ID: 4, Title: "Library Track"}, f.user.ID); !errors.Is(err, downloads.ErrNotAStream) {
		t.Errorf("a Library Track: err = %v, want ErrNotAStream", err)
	}
	if _, _, err := f.d.SaveStream(t.Context(), instance.Track{Stream: true, Live: true, URL: live}, f.user.ID); !errors.Is(err, downloads.ErrLive) {
		t.Errorf("a live Stream: err = %v, want ErrLive", err)
	}
}

func TestAStreamNoLongerCachedIsNotDownloadedAgain(t *testing.T) {
	f := newFixture(t)
	playing := instance.Track{Stream: true, Title: "Song", URL: song, Requester: 99}
	_, _, err := f.d.SaveStream(t.Context(), playing, f.user.ID)
	if !errors.Is(err, downloads.ErrNotCached) {
		t.Errorf("err = %v, want ErrNotCached", err)
	}
	if !strings.Contains(err.Error(), "Play & save") {
		t.Errorf("err = %q, want it to point to Play & save", err)
	}
	if got := f.tube.got(); len(got) != 0 {
		t.Errorf("yt-dlp ran: %q", got)
	}
}

// curator may save links and make and edit their own Playlists.
var curator = access.NewSet(access.DownloadToLibrary, access.PlaylistsCreate, access.PlaylistsEditOwn)

func TestAPlaylistLinkBecomesAPlaylistOnlyForWhoMayCreatePlaylists(t *testing.T) {
	f := newFixture(t)
	_, err := f.d.Download(t.Context(), playlistLink, f.user.ID, access.NewSet(access.DownloadToLibrary))
	if !errors.Is(err, downloads.ErrMayNotCreatePlaylists) {
		t.Errorf("err = %v, want ErrMayNotCreatePlaylists", err)
	}
	if got := f.tube.downloads(); len(got) != 0 {
		t.Errorf("downloads = %q, want none", got)
	}
	if all, _ := f.db.Playlists(t.Context()); len(all) != 0 {
		t.Errorf("Playlists = %+v, want none", all)
	}
}

func TestAPlaylistLinkInTheLibraryRefreshesOnlyForWhoMayEditThatPlaylist(t *testing.T) {
	f := newFixture(t)
	if _, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator); err != nil {
		t.Fatal(err)
	}
	other, err := f.db.CreateUser(t.Context(), "other", "h", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.Download(t.Context(), playlistLink, other.ID, curator); !errors.Is(err, downloads.ErrMayNotEditPlaylist) {
		t.Errorf("someone else's Playlist with edit own: err = %v, want ErrMayNotEditPlaylist", err)
	}
	editor := access.NewSet(access.DownloadToLibrary, access.PlaylistsEditAny)
	if _, err := f.d.Download(t.Context(), playlistLink, other.ID, editor); err != nil {
		t.Errorf("with edit any: err = %v", err)
	}
}

func TestGuestsCantDownload(t *testing.T) {
	f := newFixture(t)
	if _, err := f.d.Download(t.Context(), song, 0, curator); !errors.Is(err, egress.ErrNotAUser) {
		t.Errorf("err = %v, want ErrNotAUser", err)
	}
}

func TestNothingDownloadsWhileDownloadingLinksIsOff(t *testing.T) {
	f := newFixture(t)
	f.off.Store(true)
	if _, err := f.d.Download(t.Context(), song, f.user.ID, curator); !errors.Is(err, downloads.ErrOff) {
		t.Errorf("Download err = %v, want ErrOff", err)
	}
	f.cached[song] = filepath.Join(t.TempDir(), "cached")
	if err := os.WriteFile(f.cached[song], []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	stream := instance.Track{Stream: true, URL: song, Title: "Song"}
	if _, _, err := f.d.SaveStream(t.Context(), stream, f.user.ID); !errors.Is(err, downloads.ErrOff) {
		t.Errorf("SaveStream err = %v, want ErrOff", err)
	}
	if got := f.tube.got(); len(got) != 0 {
		t.Errorf("yt-dlp ran %q", got)
	}
}

func TestSwitchingDownloadingOffFinishesTheItemStartedAndStartsNoMore(t *testing.T) {
	f := newFixture(t)
	f.tube.during = func(link string) {
		if link == item(1).URL {
			f.off.Store(true)
		}
	}
	res, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tracks) != 2 || res.Added != 2 || res.Stopped != 3 || res.Failed != 0 || res.Playlist.Length != 2 {
		t.Errorf("result = %+v, want items 0 and 1 saved and 3 not started", res)
	}
	if got := f.tube.downloads(); len(got) != 2 {
		t.Errorf("downloads = %q, want only the first two", got)
	}
}

func TestSwitchingDownloadingOffBeforeAPlaylistsFirstItemSavesNoPlaylist(t *testing.T) {
	f := newFixture(t)
	f.tube.mu.Lock()
	info := f.tube.infos[playlistLink]
	f.tube.mu.Unlock()
	f.d = downloads.New(downloads.Options{
		Store: f.db, Blobs: f.blobs, Probe: probe, Router: f.router, YTDLP: f.tube, Dir: t.TempDir(),
		// On while the request starts, off by the time the first item would.
		Features: func() feature.Check {
			var asked atomic.Int32
			return func(context.Context, feature.ID) (bool, error) { return asked.Add(1) == 1, nil }
		}(),
	})
	_, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if !errors.Is(err, downloads.ErrOff) {
		t.Errorf("err = %v, want ErrOff", err)
	}
	if got := f.tube.downloads(); len(got) != 0 {
		t.Errorf("downloads = %q, want none of %d items", got, len(info.Entries))
	}
	if ps, _ := f.db.Playlists(t.Context()); len(ps) != 0 {
		t.Errorf("Playlists = %+v, want none", ps)
	}
}

func TestSwitchingDownloadingOffAfterAFailedFirstItemSaysWhatFailedAndWhatStopped(t *testing.T) {
	f := newFixture(t)
	f.tube.broken[item(0).URL] = true
	f.tube.during = func(link string) {
		if link == item(0).URL {
			f.off.Store(true)
		}
	}
	res, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatalf("err = %v, want the partial result", err)
	}
	if len(res.Tracks) != 0 || res.Failed != 1 || res.Stopped != 4 {
		t.Errorf("result = %+v, want 1 failed, 4 not started", res)
	}
	// The Playlist was made when the save began, for Refresh to complete.
	if ps, _ := f.db.Playlists(t.Context()); len(ps) != 1 || ps[0].Length != 0 || ps[0].SourceURL != playlistLink {
		t.Errorf("Playlists = %+v, want the empty Playlist of the link", ps)
	}
}

func TestAPlaylistSaveMakesItsPlaylistFirstAndAddsEachItemAsItIsSaved(t *testing.T) {
	f := newFixture(t)
	_, l, err := f.d.Look(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	s, err := f.d.BeginPlaylist(t.Context(), l, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s.Playlist.Name != "Road trip" || s.Playlist.SourceURL != playlistLink || s.Playlist.Length != 0 {
		t.Errorf("Playlist at the start = %+v, want Road trip from the link, empty", s.Playlist)
	}
	entries := l.Entries
	if len(entries) != 5 || entries[3].Link != item(3).URL || entries[3].Title != "Item 3" || entries[3].Artist != "Band" || entries[3].Duration != time.Minute {
		t.Errorf("entries = %+v, want the 5 items with what the listing says of them", entries)
	}
	// Items may be saved out of order: the Playlist follows the saves.
	for _, i := range []int{3, 0} {
		if _, _, err := f.d.SaveItem(t.Context(), s, i); err != nil {
			t.Fatal(err)
		}
	}
	tracks, _ := f.db.PlaylistTracks(t.Context(), s.Playlist.ID)
	if len(tracks) != 2 || tracks[0].SourceURL != item(3).URL || tracks[1].SourceURL != item(0).URL {
		t.Errorf("Playlist Tracks = %+v, want items 3 and 0", tracks)
	}
}

func TestSwitchingDownloadingOffStopsARefreshBetweenItems(t *testing.T) {
	f := newFixture(t)
	res, err := f.d.Download(t.Context(), playlistLink, f.user.ID, curator)
	if err != nil {
		t.Fatal(err)
	}
	f.tube.mu.Lock()
	listInfo := f.tube.infos[playlistLink]
	listInfo.Entries = append(listInfo.Entries, item(7), item(8))
	f.tube.infos[playlistLink] = listInfo
	f.tube.during = func(link string) {
		if link == item(7).URL {
			f.off.Store(true)
		}
	}
	f.tube.mu.Unlock()
	ref, err := f.d.Refresh(t.Context(), res.Playlist.ID, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ref.Added != 1 || ref.Stopped != 1 || ref.Playlist.Length != 6 {
		t.Errorf("refresh = %+v, want item 7 added and item 8 not started", ref)
	}
	if _, err := f.d.Refresh(t.Context(), res.Playlist.ID, f.user.ID); !errors.Is(err, downloads.ErrOff) {
		t.Errorf("a refresh while off: err = %v, want ErrOff", err)
	}
}
