// Package streams plays links as Streams (PRD 4.5): it asks yt-dlp what a
// link holds, through the Egress picked for whoever asked (PRD 3.2), and
// fetches its audio into the Stream cache, outside the Library. Live
// audio is never cached: it plays as it comes.
package streams

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/weblink"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// DefaultPlaylistMax is how many items of a playlist link play when
// Options.PlaylistMax is nil: the Host setting's default.
const DefaultPlaylistMax = 100

// fetchTimeout bounds fetching one Stream's audio, waiting for an Egress
// included.
const fetchTimeout = 30 * time.Minute

// YTDLP runs yt-dlp; ytdlp.Program is one.
type YTDLP interface {
	Info(ctx context.Context, link, proxy string) (ytdlp.Info, error)
	Download(ctx context.Context, link, proxy, dst string) error
	Pipe(ctx context.Context, link, proxy string) (io.ReadCloser, error)
}

// Options configures a Streamer.
type Options struct {
	Router egress.Routes
	YTDLP  YTDLP
	Cache  *Cache
	// Decode starts decoding an audio file to PCM from the position from
	// on; nil means audio.Decode.
	Decode func(path string, from time.Duration) (io.ReadCloser, error)
	// DecodeReader starts decoding audio read from r to PCM; nil means
	// audio.DecodeReader.
	DecodeReader func(r io.Reader) (io.ReadCloser, error)
	// Limits returns the Host's limits for the cache, which is pruned
	// after each download; nil means DefaultLimits.
	Limits func(ctx context.Context) (Limits, error)
	// PlaylistMax returns how many items of a playlist link play: the
	// Host's playlist link setting, which saves follow too. nil means
	// DefaultPlaylistMax.
	PlaylistMax func(ctx context.Context) (int, error)
	Log         *slog.Logger
}

// Streamer turns links into Streams and opens their audio.
type Streamer struct {
	o Options

	mu sync.Mutex
	// fetches are the downloads under way, by link.
	fetches map[string]*fetch
}

// fetch is one download into the cache; done closes once path or err is
// set. It runs while anyone waits for it: waiters counts them (guarded by
// the Streamer's mu), and stop ends it once the last stops waiting.
type fetch struct {
	done    chan struct{}
	path    string
	err     error
	waiters int
	stop    context.CancelFunc

	// told is what the download told last, and listeners are the
	// waiters' listeners (package progress), so that each waiter hears
	// why it waits, whoever started the download.
	tmu       sync.Mutex
	told      *progress.Report
	listeners map[*listener]struct{}
}

// listener is one waiter's listener on a fetch.
type listener struct{ ctx context.Context }

// tell passes r on to every waiter and keeps it for those who come later.
// It is a progress listener, so it doesn't block.
func (f *fetch) tell(r progress.Report) {
	f.tmu.Lock()
	defer f.tmu.Unlock()
	f.told = &r
	for l := range f.listeners {
		progress.Tell(l.ctx, r)
	}
}

// listen passes what f tells on to ctx's listener, starting with what it
// told last, until the returned func is called.
func (f *fetch) listen(ctx context.Context) (stop func()) {
	l := &listener{ctx: ctx}
	f.tmu.Lock()
	defer f.tmu.Unlock()
	if f.told != nil {
		progress.Tell(ctx, *f.told)
	}
	if f.listeners == nil {
		f.listeners = map[*listener]struct{}{}
	}
	f.listeners[l] = struct{}{}
	return func() {
		f.tmu.Lock()
		defer f.tmu.Unlock()
		delete(f.listeners, l)
	}
}

// New returns a Streamer.
func New(o Options) *Streamer {
	if o.Decode == nil {
		o.Decode = audio.Decode
	}
	if o.DecodeReader == nil {
		o.DecodeReader = audio.DecodeReader
	}
	if o.Limits == nil {
		o.Limits = func(context.Context) (Limits, error) { return DefaultLimits, nil }
	}
	if o.PlaylistMax == nil {
		o.PlaylistMax = func(context.Context) (int, error) { return DefaultPlaylistMax, nil }
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Streamer{o: o, fetches: map[string]*fetch{}}
}

// Resolve returns the Streams link stands for, as user asks for them: one,
// or a playlist's first items. Everything yt-dlp does for it goes through
// an Egress picked for user, who must be a User (0 is none, such as a
// Guest). The first Stream's audio is fetched before Resolve returns,
// unless it is live, so that it can play at once.
func (s *Streamer) Resolve(ctx context.Context, link string, user int64) ([]instance.Track, error) {
	found, err := s.Look(ctx, link, user)
	if err != nil || found.Listing == nil {
		return found.Tracks, err
	}
	return s.Start(ctx, found.Listing)
}

// Found is what Look found a link holds: one Stream, or a playlist's
// Listing.
type Found struct {
	// Tracks is the one Stream, ready to play; nil for a playlist.
	Tracks []instance.Track
	// Listing is the playlist's; nil for one Stream.
	Listing *Listing
	// List is the playlist the link named besides its one item, which
	// wasn't expanded (ytdlp.Info.List); "" if none.
	List string
}

// Listing is a playlist link read but not played yet.
type Listing struct {
	// Name and Items are the playlist's name and how many items it has.
	Name  string
	Items int
	// Tracks are the Streams that would play: its first items up to the
	// Host's cap, those that can't play left out.
	Tracks []instance.Track
}

// Look is Resolve, but stops at a playlist: it gives the playlist's
// Listing, with nothing fetched and no Egress held, so that whoever asked
// can confirm it first, then Start it. One item it carries on with, as
// Resolve does, and gives its Stream, ready to play.
func (s *Streamer) Look(ctx context.Context, link string, user int64) (Found, error) {
	if !weblink.Valid(link) {
		return Found{}, weblink.ErrNotALink
	}
	rt, err := s.o.Router.Route(ctx, egress.Job{User: user, URL: link})
	if err != nil {
		return Found{}, err
	}
	progress.Tell(ctx, progress.Report{Phase: progress.Reading})
	info, err := s.o.YTDLP.Info(ctx, link, rt.Proxy())
	if err != nil {
		rt.Done(context.WithoutCancel(ctx))
		return Found{}, err
	}
	if info.IsPlaylist() {
		rt.Done(context.WithoutCancel(ctx))
		limit, err := s.o.PlaylistMax(ctx)
		if err != nil {
			return Found{}, fmt.Errorf("read the playlist link setting: %w", err)
		}
		progress.Tell(ctx, progress.Report{Phase: progress.Reading, Playlist: progress.Playlist{Name: info.Title, Items: len(info.Entries)}})
		l := &Listing{Name: info.Title, Items: len(info.Entries)}
		for _, e := range info.Entries {
			if len(l.Tracks) == limit {
				break
			}
			if e.Link() == "" || e.Upcoming() {
				continue
			}
			l.Tracks = append(l.Tracks, stream(e, user))
		}
		if len(l.Tracks) == 0 {
			return Found{}, ytdlp.ErrEmptyPlaylist
		}
		return Found{Listing: l}, nil
	}
	if info.Upcoming() {
		rt.Done(context.WithoutCancel(ctx))
		return Found{}, ytdlp.ErrNotStarted
	}
	t := stream(info, user)
	if t.URL == "" {
		t.URL = link
	}
	// It is fetched on the Route its link was read on.
	if err := s.first(ctx, t, rt); err != nil {
		return Found{}, err
	}
	return Found{Tracks: []instance.Track{t}, List: info.List}, nil
}

// Start fetches the first of a playlist's Streams, through an Egress
// picked for whoever asked, and gives them all, ready to play.
func (s *Streamer) Start(ctx context.Context, l *Listing) ([]instance.Track, error) {
	if err := s.first(ctx, l.Tracks[0], nil); err != nil {
		return nil, err
	}
	return l.Tracks, nil
}

// first fetches t's audio through rt, or if nil a Route for its
// requester, unless it is live or cached already. It ends rt.
func (s *Streamer) first(ctx context.Context, t instance.Track, rt egress.Exit) error {
	_, cached := s.Cached(t.URL)
	if t.Live || cached {
		if rt != nil {
			rt.Done(context.WithoutCancel(ctx))
		}
		return nil
	}
	progress.Tell(ctx, progress.Report{Phase: progress.Fetching, Item: t.Title})
	_, err := s.fetch(ctx, t, rt)
	return err
}

// stream is the Stream for what info describes, asked for by user.
func stream(info ytdlp.Info, user int64) instance.Track {
	t := instance.Track{Stream: true, Title: info.Title, Artist: info.Artist(), URL: info.Link(), Requester: user, Live: info.Live()}
	if t.Title == "" {
		t.Title = t.URL
	}
	if !t.Live {
		t.Duration = info.Duration()
	}
	return t
}

// Cached returns the file in the Stream cache that holds the audio of the
// Stream from link, if the cache has it.
func (s *Streamer) Cached(link string) (string, bool) {
	return s.o.Cache.Path(link)
}

// Upcoming fetches t's audio ahead, in the background, if it is a Stream
// that isn't live or cached yet; for instance.Options.Upcoming.
func (s *Streamer) Upcoming(t instance.Track) {
	if !t.Stream || t.Live {
		return
	}
	if _, ok := s.Cached(t.URL); ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()
		if _, err := s.fetch(ctx, t, nil); err != nil {
			s.o.Log.Warn("couldn't fetch a Stream ahead", "url", t.URL, "err", err)
		}
	}()
}

// fetch returns the cached file with t's audio, downloading it through rt
// or, if nil, a Route for t's requester. A download already under way is
// waited for, not started again; one nobody waits for any more stops, so
// that cancelling a Link job stops yt-dlp. It ends rt.
func (s *Streamer) fetch(ctx context.Context, t instance.Track, rt egress.Exit) (string, error) {
	if path, ok := s.Cached(t.URL); ok {
		if rt != nil {
			rt.Done(context.WithoutCancel(ctx))
		}
		return path, nil
	}
	s.mu.Lock()
	f, ok := s.fetches[t.URL]
	if !ok {
		dctx, stop := context.WithTimeout(context.Background(), fetchTimeout)
		f = &fetch{done: make(chan struct{}), stop: stop}
		s.fetches[t.URL] = f
		go s.download(dctx, f, t, rt)
	} else if rt != nil {
		rt.Done(context.WithoutCancel(ctx))
	}
	f.waiters++
	s.mu.Unlock()
	defer f.listen(ctx)()
	select {
	case <-f.done:
		return f.path, f.err
	case <-ctx.Done():
		s.mu.Lock()
		f.waiters--
		if f.waiters == 0 {
			// Whoever asks next starts afresh.
			f.stop()
			s.forget(t.URL, f)
		}
		s.mu.Unlock()
		return "", ctx.Err()
	}
}

// download carries out f on ctx: it downloads t's audio through rt, or a
// Route for t's requester, into the cache, and then prunes the cache. It
// runs on its own context, not its waiters', so that it runs on for the
// others when one stops waiting.
func (s *Streamer) download(ctx context.Context, f *fetch, t instance.Track, rt egress.Exit) {
	defer f.stop()
	defer func() {
		s.mu.Lock()
		s.forget(t.URL, f)
		s.mu.Unlock()
		close(f.done)
	}()
	if rt == nil {
		// Its waiters hear when the Route waits for an Egress, and that
		// the fetch goes on once it is online.
		var waited atomic.Bool
		rctx := progress.With(ctx, func(r progress.Report) {
			waited.Store(true)
			f.tell(r)
		})
		rt, f.err = s.o.Router.Route(rctx, egress.Job{User: t.Requester, URL: t.URL})
		if f.err != nil {
			return
		}
		if waited.Load() {
			f.tell(progress.Report{Phase: progress.Fetching, Item: t.Title})
		}
	}
	f.path, f.err = s.o.Cache.Put(t.URL, func(tmp string) error {
		return s.o.YTDLP.Download(ctx, t.URL, rt.Proxy(), tmp)
	})
	rt.Done(context.WithoutCancel(ctx))
	if f.err != nil {
		return
	}
	s.prune(ctx)
}

// forget stops listing f as link's download under way, unless another
// took its place. s.mu must be held.
func (s *Streamer) forget(link string, f *fetch) {
	if s.fetches[link] == f {
		delete(s.fetches, link)
	}
}

// prune prunes the cache to the Host's limits.
func (s *Streamer) prune(ctx context.Context) {
	l, err := s.o.Limits(ctx)
	if err != nil {
		s.o.Log.Error("look up the Stream cache's limits", "err", err)
		return
	}
	if err := s.o.Cache.Prune(l); err != nil {
		s.o.Log.Error("prune the Stream cache", "err", err)
	}
}

// PruneEvery prunes the cache to the Host's limits now and every d until
// ctx ends, so that it shrinks by age even while nothing is downloaded.
func (s *Streamer) PruneEvery(ctx context.Context, d time.Duration) {
	tick := time.NewTicker(d)
	defer tick.Stop()
	for {
		s.prune(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Open starts decoding t's audio from the position from on, for
// instance.Options.OpenStream. It returns at once: fetching the audio, or
// for live audio routing it and starting yt-dlp, waits for the first
// read. Meanwhile it tells ctx's listener (package progress) why the
// audio isn't there yet: Fetching, or WaitingForEgress with the Egress's
// name. Audio already in the cache is there at once: nothing is told.
func (s *Streamer) Open(ctx context.Context, t instance.Track, from time.Duration) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancel(ctx)
	return &lazy{cancel: cancel, open: func() (io.ReadCloser, error) {
		if _, ok := s.Cached(t.URL); !ok || t.Live {
			progress.Tell(ctx, progress.Report{Phase: progress.Fetching, Item: t.Title})
		}
		if t.Live {
			return s.openLive(ctx, t)
		}
		fctx, fcancel := context.WithTimeout(ctx, fetchTimeout)
		defer fcancel()
		path, err := s.fetch(fctx, t, nil)
		if err != nil {
			return nil, fmt.Errorf("fetch the Stream %s: %w", t.URL, err)
		}
		return s.o.Decode(path, from)
	}}, nil
}

// openLive routes t for its requester and decodes its audio as yt-dlp
// streams it. Closing the decoder ends yt-dlp and the Route.
func (s *Streamer) openLive(ctx context.Context, t instance.Track) (io.ReadCloser, error) {
	rt, err := s.o.Router.Route(ctx, egress.Job{User: t.Requester, URL: t.URL})
	if err != nil {
		return nil, err
	}
	done := func() { rt.Done(context.WithoutCancel(ctx)) }
	pipe, err := s.o.YTDLP.Pipe(ctx, t.URL, rt.Proxy())
	if err != nil {
		done()
		return nil, err
	}
	dec, err := s.o.DecodeReader(pipe)
	if err != nil {
		pipe.Close()
		done()
		return nil, err
	}
	return live{ReadCloser: dec, pipe: pipe, done: done}, nil
}

// live is live audio as it is decoded from yt-dlp's pipe.
type live struct {
	io.ReadCloser
	pipe io.Closer
	done func()
}

// Close ends yt-dlp first, so that the decoder isn't left waiting for
// it, then the decoder and the Route.
func (l live) Close() error {
	l.pipe.Close()
	err := l.ReadCloser.Close()
	l.done()
	return err
}

// errClosed is a read from a closed source.
var errClosed = errors.New("the Stream was closed")

// lazy is a source opened on its first read.
type lazy struct {
	once   sync.Once
	open   func() (io.ReadCloser, error)
	cancel context.CancelFunc

	mu     sync.Mutex
	src    io.ReadCloser
	err    error
	closed bool
}

func (l *lazy) Read(b []byte) (int, error) {
	l.once.Do(func() {
		src, err := l.open()
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.closed && src != nil {
			// Closed while it opened.
			src.Close()
			src, err = nil, errClosed
		}
		l.src, l.err = src, err
	})
	l.mu.Lock()
	src, err := l.src, l.err
	if l.closed {
		err = errClosed
	}
	l.mu.Unlock()
	if err != nil {
		return 0, err
	}
	return src.Read(b)
}

// Close stops the source, or its opening if that is under way.
func (l *lazy) Close() error {
	l.cancel()
	l.mu.Lock()
	src := l.src
	l.src, l.closed = nil, true
	l.mu.Unlock()
	if src != nil {
		return src.Close()
	}
	return nil
}
