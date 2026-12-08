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
	"net/url"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// Why a link doesn't play. Their texts are fit to show whoever sent it.
var (
	ErrNotALink      = errors.New("that isn't a web link: send one that starts with https://")
	ErrNotStarted    = errors.New("that live stream hasn't started yet")
	ErrEmptyPlaylist = errors.New("that playlist has nothing in it")
)

// DefaultPlaylistMax is how many items of a playlist link play.
const DefaultPlaylistMax = 100

// fetchTimeout bounds fetching one Stream's audio, waiting for an Egress
// included.
const fetchTimeout = 30 * time.Minute

// Route is how one yt-dlp job leaves the Host; *egress.Route is one.
type Route interface {
	// Proxy is the proxy to give yt-dlp, "" for direct.
	Proxy() string
	// Done ends the job's use of its Egress.
	Done(ctx context.Context)
}

// Router picks the Route each yt-dlp job takes.
type Router interface {
	Route(ctx context.Context, job egress.Job) (Route, error)
}

// Egress is the Router that routes through r.
func Egress(r *egress.Router) Router { return egressRouter{r} }

type egressRouter struct{ r *egress.Router }

func (e egressRouter) Route(ctx context.Context, job egress.Job) (Route, error) {
	rt, err := e.r.Route(ctx, job)
	if err != nil {
		return nil, err
	}
	return rt, nil
}

// YTDLP runs yt-dlp; ytdlp.Program is one.
type YTDLP interface {
	Info(ctx context.Context, link, proxy string) (ytdlp.Info, error)
	Download(ctx context.Context, link, proxy, dst string) error
	Pipe(ctx context.Context, link, proxy string) (io.ReadCloser, error)
}

// Options configures a Streamer.
type Options struct {
	Router Router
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
	// PlaylistMax is how many items of a playlist play;
	// DefaultPlaylistMax if 0.
	PlaylistMax int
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
// set.
type fetch struct {
	done chan struct{}
	path string
	err  error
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
	if o.PlaylistMax == 0 {
		o.PlaylistMax = DefaultPlaylistMax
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
	if !webLink(link) {
		return nil, ErrNotALink
	}
	rt, err := s.o.Router.Route(ctx, egress.Job{User: user, URL: link})
	if err != nil {
		return nil, err
	}
	info, err := s.o.YTDLP.Info(ctx, link, rt.Proxy())
	if err != nil {
		rt.Done(context.WithoutCancel(ctx))
		return nil, err
	}
	var out []instance.Track
	if info.IsPlaylist() {
		for _, e := range info.Entries {
			if len(out) == s.o.PlaylistMax {
				break
			}
			if e.Link() == "" || e.Upcoming() {
				continue
			}
			out = append(out, stream(e, user))
		}
		if len(out) == 0 {
			rt.Done(context.WithoutCancel(ctx))
			return nil, ErrEmptyPlaylist
		}
	} else {
		if info.Upcoming() {
			rt.Done(context.WithoutCancel(ctx))
			return nil, ErrNotStarted
		}
		t := stream(info, user)
		if t.URL == "" {
			t.URL = link
		}
		out = []instance.Track{t}
	}
	first := out[0]
	if first.Live {
		rt.Done(context.WithoutCancel(ctx))
		return out, nil
	}
	if _, ok := s.Cached(first.URL); ok {
		rt.Done(context.WithoutCancel(ctx))
		return out, nil
	}
	// The first is fetched on the Route its link was read on.
	if _, err := s.fetch(ctx, first, rt); err != nil {
		return nil, err
	}
	return out, nil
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

// webLink reports whether link is an http or https link: yt-dlp is never
// handed a file, or one of its search prefixes.
func webLink(link string) bool {
	u, err := url.Parse(link)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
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
// waited for, not started again. It ends rt.
func (s *Streamer) fetch(ctx context.Context, t instance.Track, rt Route) (string, error) {
	if path, ok := s.Cached(t.URL); ok {
		if rt != nil {
			rt.Done(context.WithoutCancel(ctx))
		}
		return path, nil
	}
	s.mu.Lock()
	f, ok := s.fetches[t.URL]
	if !ok {
		f = &fetch{done: make(chan struct{})}
		s.fetches[t.URL] = f
		go s.download(f, t, rt)
	} else if rt != nil {
		rt.Done(context.WithoutCancel(ctx))
	}
	s.mu.Unlock()
	select {
	case <-f.done:
		return f.path, f.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// download carries out f: it downloads t's audio through rt, or a Route
// for t's requester, into the cache, and then prunes the cache. It runs
// to its end even if whoever started it stops waiting, so that others
// can use it.
func (s *Streamer) download(f *fetch, t instance.Track, rt Route) {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	defer func() {
		s.mu.Lock()
		delete(s.fetches, t.URL)
		s.mu.Unlock()
		close(f.done)
	}()
	if rt == nil {
		rt, f.err = s.o.Router.Route(ctx, egress.Job{User: t.Requester, URL: t.URL})
		if f.err != nil {
			return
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
// read.
func (s *Streamer) Open(t instance.Track, from time.Duration) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancel(context.Background())
	return &lazy{cancel: cancel, open: func() (io.ReadCloser, error) {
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
