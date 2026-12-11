package streams_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/streams"
	"github.com/AckermannM/acoustic-bot/internal/weblink"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// router is a fake Router: each User's jobs leave through their own
// Egress, "socks5://egress-<user>".
type router struct {
	mu   sync.Mutex
	jobs []egress.Job
	open int
	err  error
	// offline, if set, is the Egress each Route waits for, as the Router
	// tells it, until online closes.
	offline string
	online  chan struct{}
	waits   int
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

func (r *router) Route(ctx context.Context, j egress.Job) (egress.Exit, error) {
	r.mu.Lock()
	offline, online := r.offline, r.online
	if offline != "" {
		r.waits++
	}
	r.mu.Unlock()
	if offline != "" {
		progress.Tell(ctx, progress.Report{Phase: progress.WaitingForEgress, Egress: offline, Wait: 10 * time.Minute})
		select {
		case <-online:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return nil, r.err
	}
	r.jobs = append(r.jobs, j)
	r.open++
	return &route{r: r, proxy: fmt.Sprintf("socks5://egress-%d", j.User)}, nil
}

// waiting is how many Routes waited for an Egress so far.
func (r *router) waiting() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.waits
}

// stillOpen is how many Routes weren't Done.
func (r *router) stillOpen() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.open
}

// tube is a fake yt-dlp: it knows some links and records every run with
// the proxy it went through.
type tube struct {
	mu    sync.Mutex
	infos map[string]ytdlp.Info
	// runs are "info|download|pipe <link> via <proxy>".
	runs []string
	// fail fails downloads.
	fail error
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

func (y *tube) Info(_ context.Context, link, proxy string) (ytdlp.Info, error) {
	y.record("info", link, proxy)
	info, ok := y.infos[link]
	if !ok {
		return ytdlp.Info{}, errors.New("Unsupported URL: " + link)
	}
	return info, nil
}

func (y *tube) Download(_ context.Context, link, proxy, dst string) error {
	y.record("download", link, proxy)
	if y.fail != nil {
		return y.fail
	}
	return os.WriteFile(dst, []byte("audio of "+link), 0o600)
}

func (y *tube) Pipe(_ context.Context, link, proxy string) (io.ReadCloser, error) {
	y.record("pipe", link, proxy)
	return io.NopCloser(strings.NewReader("live audio of " + link)), nil
}

// decoded is what the fake decoders return: the bytes they were given,
// and from where.
type decoded struct {
	io.Reader
	closed *bool
}

func (d decoded) Close() error { *d.closed = true; return nil }

type fixture struct {
	s      *streams.Streamer
	router *router
	tube   *tube
	cache  string
	closed bool
	// playlistMax is the Host's playlist link setting; 0 leaves it
	// unset.
	playlistMax int
}

const (
	song         = "https://www.youtube.com/watch?v=song"
	shortURL     = "https://youtu.be/song"
	live         = "https://www.youtube.com/watch?v=live"
	playlistLink = "https://www.youtube.com/playlist?list=playlistLink"
)

func newFixture(t *testing.T) *fixture {
	t.Helper()
	entries := make([]ytdlp.Info, 101)
	for i := range entries {
		entries[i] = ytdlp.Info{URL: fmt.Sprintf("https://www.youtube.com/watch?v=%d", i), Title: fmt.Sprintf("Item %d", i), Seconds: 60}
	}
	entries[1].LiveStatus = "is_live"
	f := &fixture{router: &router{}, tube: &tube{infos: map[string]ytdlp.Info{
		shortURL:                               {Type: "video", Title: "Song", ArtistName: "Band", Seconds: 200, WebpageURL: song},
		song:                                   {Type: "video", Title: "Song", ArtistName: "Band", Seconds: 200, WebpageURL: song},
		live:                                   {Type: "video", Title: "Live", Uploader: "Channel", IsLive: true, WebpageURL: live},
		playlistLink:                           {Type: "playlist", Title: "Road trip", Entries: entries},
		"https://www.youtube.com/watch?v=soon": {Type: "video", Title: "Soon", LiveStatus: "is_upcoming"},
		"https://www.youtube.com/playlist?list=empty": {Type: "playlist", Title: "Empty", Entries: []ytdlp.Info{}},
	}}}
	f.cache = filepath.Join(t.TempDir(), "cache")
	cache, err := streams.OpenCache(f.cache)
	if err != nil {
		t.Fatal(err)
	}
	f.s = streams.New(streams.Options{
		Router: f.router,
		YTDLP:  f.tube,
		Cache:  cache,
		PlaylistMax: func(context.Context) (int, error) {
			if f.playlistMax == 0 {
				return store.DefaultLinkPlaylistMax, nil
			}
			return f.playlistMax, nil
		},
		Decode: func(path string, from time.Duration) (io.ReadCloser, error) {
			b, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			return decoded{Reader: strings.NewReader(fmt.Sprintf("%s from %v", b, from)), closed: &f.closed}, nil
		},
		DecodeReader: func(r io.Reader) (io.ReadCloser, error) {
			return decoded{Reader: r, closed: &f.closed}, nil
		},
	})
	return f
}

func readAll(t *testing.T, rc io.ReadCloser) string {
	t.Helper()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestALinkResolvesToAStreamFetchedThroughTheRequestersEgress(t *testing.T) {
	f := newFixture(t)
	got, err := f.s.Resolve(t.Context(), shortURL, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := instance.Track{Stream: true, Title: "Song", Artist: "Band", URL: song, Duration: 200 * time.Second, Requester: 3}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("Resolve = %+v, want %+v", got, want)
	}
	if j := f.router.jobs; len(j) != 1 || j[0].User != 3 || j[0].Origin != 0 || j[0].URL != shortURL {
		t.Errorf("jobs = %+v, want one for User 3", j)
	}
	// The audio is fetched at once, so that it can play at once.
	runs := []string{"info " + shortURL + " via socks5://egress-3", "download " + song + " via socks5://egress-3"}
	if !slices.Equal(f.tube.got(), runs) {
		t.Errorf("yt-dlp ran %q, want %q", f.tube.got(), runs)
	}
	if n := f.router.stillOpen(); n != 0 {
		t.Errorf("%d Routes not Done", n)
	}
	if path, ok := f.s.Cached(song); !ok || !strings.HasPrefix(path, f.cache) {
		t.Errorf("Cached = %q, %v; want the audio in the Stream cache", path, ok)
	}

	src, err := f.s.Open(t.Context(), got[0], 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if s := readAll(t, src); s != "audio of "+song+" from 30s" {
		t.Errorf("played %q, want the cached audio from 30 s", s)
	}
	if len(f.tube.got()) != 2 {
		t.Errorf("yt-dlp ran again to play: %q", f.tube.got())
	}
}

func TestALinkInTheCacheIsntDownloadedAgain(t *testing.T) {
	f := newFixture(t)
	for range 2 {
		if _, err := f.s.Resolve(t.Context(), shortURL, 3); err != nil {
			t.Fatal(err)
		}
	}
	downloads := 0
	for _, r := range f.tube.got() {
		if strings.HasPrefix(r, "download") {
			downloads++
		}
	}
	if downloads != 1 {
		t.Errorf("yt-dlp ran %q, want one download", f.tube.got())
	}
}

func TestOnlyUsersStartStreams(t *testing.T) {
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := newFixture(t)
	cache, err := streams.OpenCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := streams.New(streams.Options{
		Router: egress.NewRouter(egress.RouterOptions{Store: db, Hub: egress.NewHub(egress.Options{})}).Routes(),
		YTDLP:  f.tube,
		Cache:  cache,
	})
	if _, err := s.Resolve(t.Context(), song, 0); !errors.Is(err, egress.ErrNotAUser) {
		t.Errorf("Resolve for nobody = %v, want ErrNotAUser", err)
	}
	if runs := f.tube.got(); len(runs) != 0 {
		t.Errorf("yt-dlp ran %q for nobody", runs)
	}
}

func TestARefusalFromTheEgressesIsPassedOn(t *testing.T) {
	f := newFixture(t)
	f.router.err = egress.ErrQuotaUsed
	if _, err := f.s.Resolve(t.Context(), song, 3); !errors.Is(err, egress.ErrQuotaUsed) {
		t.Errorf("Resolve = %v, want ErrQuotaUsed", err)
	}
	if runs := f.tube.got(); len(runs) != 0 {
		t.Errorf("yt-dlp ran %q", runs)
	}
}

func TestOnlyWebLinksAreTaken(t *testing.T) {
	f := newFixture(t)
	for _, bad := range []string{"", "file:///etc/passwd", "ytsearch:never gonna", "/data/blobs/x", "https://"} {
		if _, err := f.s.Resolve(t.Context(), bad, 3); !errors.Is(err, weblink.ErrNotALink) {
			t.Errorf("Resolve(%q) = %v, want ErrNotALink", bad, err)
		}
	}
	if runs := f.tube.got(); len(runs) != 0 {
		t.Errorf("yt-dlp ran %q", runs)
	}
}

func TestALiveStreamPlaysAsItComesAndIsNeverCached(t *testing.T) {
	f := newFixture(t)
	got, err := f.s.Resolve(t.Context(), live, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].Stream || !got[0].Live || got[0].Duration != 0 || got[0].Artist != "Channel" {
		t.Fatalf("Resolve = %+v, want one live Stream", got)
	}
	src, err := f.s.Open(t.Context(), got[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	if n := f.router.stillOpen(); n != 0 {
		t.Errorf("a Route is held before the Stream is read")
	}
	if s := readAll(t, src); s != "live audio of "+live {
		t.Errorf("played %q", s)
	}
	runs := []string{"info " + live + " via socks5://egress-3", "pipe " + live + " via socks5://egress-3"}
	if !slices.Equal(f.tube.got(), runs) {
		t.Errorf("yt-dlp ran %q, want %q", f.tube.got(), runs)
	}
	if !f.closed {
		t.Error("the decoder wasn't closed")
	}
	if n := f.router.stillOpen(); n != 0 {
		t.Errorf("%d Routes not Done after the live Stream ended", n)
	}
	if _, ok := f.s.Cached(live); ok {
		t.Error("a live Stream was cached")
	}
	if n := countFiles(t, f.cache); n != 0 {
		t.Errorf("%d files in the cache", n)
	}
}

func TestALiveStreamYetToStartIsRefused(t *testing.T) {
	f := newFixture(t)
	if _, err := f.s.Resolve(t.Context(), "https://www.youtube.com/watch?v=soon", 3); !errors.Is(err, ytdlp.ErrNotStarted) {
		t.Errorf("Resolve = %v, want ErrNotStarted", err)
	}
}

func TestAPlaylistLinkGivesAsManyItemsAsTheHostsCapAllows(t *testing.T) {
	f := newFixture(t)
	f.playlistMax = 5
	got, err := f.s.Resolve(t.Context(), playlistLink, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[4].Title != "Item 4" {
		t.Errorf("Resolve gave %d Streams, want the Host's cap of 5", len(got))
	}
}

func TestAPlaylistLinkGivesItsFirst100ItemsAsStreams(t *testing.T) {
	f := newFixture(t)
	got, err := f.s.Resolve(t.Context(), playlistLink, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 100 {
		t.Fatalf("Resolve gave %d Streams, want 100", len(got))
	}
	for i, tr := range got {
		if !tr.Stream || tr.Requester != 3 || tr.URL != fmt.Sprintf("https://www.youtube.com/watch?v=%d", i) || tr.Title != fmt.Sprintf("Item %d", i) {
			t.Errorf("Stream %d = %+v", i, tr)
		}
	}
	if !got[1].Live || got[0].Live || got[0].Duration != time.Minute {
		t.Errorf("Streams 0 and 1 = %+v, %+v", got[0], got[1])
	}
	// Only the first is fetched at once; the rest when they come up.
	if runs := f.tube.got(); len(runs) != 2 || runs[1] != "download https://www.youtube.com/watch?v=0 via socks5://egress-3" {
		t.Errorf("yt-dlp ran %q", runs)
	}
	if _, err := f.s.Resolve(t.Context(), "https://www.youtube.com/playlist?list=empty", 3); !errors.Is(err, ytdlp.ErrEmptyPlaylist) {
		t.Errorf("an empty playlist = %v, want ErrEmptyPlaylist", err)
	}
}

func TestAStreamNotFetchedYetIsFetchedWhenItIsRead(t *testing.T) {
	f := newFixture(t)
	got, err := f.s.Resolve(t.Context(), playlistLink, 3)
	if err != nil {
		t.Fatal(err)
	}
	third := got[2]
	src, err := f.s.Open(t.Context(), third, 0)
	if err != nil {
		t.Fatal(err)
	}
	if runs := f.tube.got(); len(runs) != 2 {
		t.Errorf("Open ran yt-dlp before the first read: %q", runs)
	}
	if s := readAll(t, src); s != "audio of "+third.URL+" from 0s" {
		t.Errorf("played %q", s)
	}
	if runs := f.tube.got(); runs[len(runs)-1] != "download "+third.URL+" via socks5://egress-3" {
		t.Errorf("yt-dlp ran %q", runs)
	}
	if n := f.router.stillOpen(); n != 0 {
		t.Errorf("%d Routes not Done", n)
	}
}

func TestAStreamThatComesUpNextIsFetchedAheadOnce(t *testing.T) {
	f := newFixture(t)
	got, err := f.s.Resolve(t.Context(), playlistLink, 3)
	if err != nil {
		t.Fatal(err)
	}
	third := got[2]
	f.s.Upcoming(third)
	f.s.Upcoming(got[1]) // live: nothing to fetch
	src, err := f.s.Open(t.Context(), third, 0)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, src)
	downloads := 0
	for _, r := range f.tube.got() {
		if r == "download "+third.URL+" via socks5://egress-3" {
			downloads++
		}
		if strings.Contains(r, got[1].URL) {
			t.Errorf("yt-dlp ran %q for the live one", r)
		}
	}
	if downloads != 1 {
		t.Errorf("yt-dlp ran %q, want one download of the third", f.tube.got())
	}
}

func TestAFailedFetchFailsTheRead(t *testing.T) {
	f := newFixture(t)
	f.tube.fail = errors.New("HTTP Error 403")
	if _, err := f.s.Resolve(t.Context(), song, 3); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("Resolve = %v, want the download's failure", err)
	}
	src, err := f.s.Open(t.Context(), instance.Track{Stream: true, URL: song, Requester: 3}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(&bytes.Buffer{}, src); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("read = %v, want the download's failure", err)
	}
	src.Close()
}

// heard collects the Reports told to a context, in order.
type heard struct {
	mu      sync.Mutex
	reports []progress.Report
}

func (h *heard) ctx(t *testing.T) context.Context {
	return progress.With(t.Context(), func(r progress.Report) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.reports = append(h.reports, r)
	})
}

// phases are the phases told so far, each with what names it.
func (h *heard) phases() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, r := range h.reports {
		out = append(out, string(r.Phase)+" "+r.Item+r.Egress)
	}
	return out
}

func TestOpeningAStreamNotFetchedYetSaysItIsFetching(t *testing.T) {
	f := newFixture(t)
	var h heard
	a := instance.Track{Stream: true, Title: "Song", URL: song, Requester: 3}
	src, err := f.s.Open(h.ctx(t), a, 0)
	if err != nil {
		t.Fatal(err)
	}
	if p := h.phases(); len(p) != 0 {
		t.Errorf("told %q before the first read", p)
	}
	readAll(t, src)
	if p := h.phases(); !slices.Equal(p, []string{"fetching Song"}) {
		t.Errorf("told %q, want fetching", p)
	}

	// Cached now: nothing to wait for, nothing to say.
	var again heard
	src, err = f.s.Open(again.ctx(t), a, 0)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, src)
	if p := again.phases(); len(p) != 0 {
		t.Errorf("told %q for a cached Stream, want nothing", p)
	}
}

func TestAStreamFetchedAheadThatWaitsForAnEgressSaysWhichOne(t *testing.T) {
	f := newFixture(t)
	f.router.offline, f.router.online = "Home PC", make(chan struct{})
	a := instance.Track{Stream: true, Title: "Song", URL: song, Requester: 3}
	f.s.Upcoming(a)
	// The fetch ahead waits for the Egress before the Stream is read.
	for f.router.waiting() == 0 {
		time.Sleep(time.Millisecond)
	}
	var h heard
	src, err := f.s.Open(h.ctx(t), a, 0)
	if err != nil {
		t.Fatal(err)
	}
	read := make(chan string)
	go func() {
		b, _ := io.ReadAll(src)
		read <- string(b)
	}()
	want := []string{"fetching Song", "waiting-for-egress Home PC"}
	for !slices.Equal(h.phases(), want) {
		time.Sleep(time.Millisecond)
	}
	close(f.router.online)
	if s := <-read; s != "audio of "+song+" from 0s" {
		t.Errorf("played %q", s)
	}
	src.Close()
	want = append(want, "fetching Song")
	if p := h.phases(); !slices.Equal(p, want) {
		t.Errorf("told %q, want %q", p, want)
	}
}

func TestTheCacheIsPrunedToTheHostsLimitsAfterADownload(t *testing.T) {
	f := newFixture(t)
	cache, err := streams.OpenCache(f.cache)
	if err != nil {
		t.Fatal(err)
	}
	s := streams.New(streams.Options{
		Router: f.router, YTDLP: f.tube, Cache: cache,
		Limits: func(context.Context) (streams.Limits, error) {
			return streams.Limits{MaxAge: time.Hour, MaxBytes: int64(len("audio of " + song))}, nil
		},
	})
	if _, err := s.Resolve(t.Context(), song, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(t.Context(), "https://www.youtube.com/playlist?list=playlistLink", 3); err != nil {
		t.Fatal(err)
	}
	if n := countFiles(t, f.cache); n != 1 {
		t.Errorf("%d files cached, want 1 under a one-file limit", n)
	}
}
