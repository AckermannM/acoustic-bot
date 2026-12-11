package linkjobs_test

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
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/streams"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// router is a fake Router: each User's jobs leave through their own
// Egress, "socks5://egress-<user>". While offline, a job waits for
// online to close, saying so as the Router does.
type router struct {
	mu      sync.Mutex
	open    int
	offline chan struct{}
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
	if r.offline != nil {
		progress.Tell(ctx, progress.Report{Phase: progress.WaitingForEgress, Egress: "Bob's", Wait: 10 * time.Minute})
		select {
		case <-r.offline:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.open++
	return &route{r: r, proxy: fmt.Sprintf("socks5://egress-%d", j.User)}, nil
}

// stillOpen is how many Routes weren't Done.
func (r *router) stillOpen() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.open
}

// tube is a fake yt-dlp that knows some links. A download of a link in
// hang runs until its context ends, and records that it was stopped.
type tube struct {
	infos map[string]ytdlp.Info
	hang  map[string]bool
	// gates hold a link's download until closed; broken links fail.
	gates  map[string]chan struct{}
	broken map[string]bool

	mu      sync.Mutex
	started chan string
	stopped []string
	reads   int
	// order is every link downloaded, in the order each started.
	order []string
}

func (y *tube) Info(_ context.Context, link, _ string) (ytdlp.Info, error) {
	y.mu.Lock()
	y.reads++
	y.mu.Unlock()
	info, ok := y.infos[link]
	if !ok {
		return ytdlp.Info{}, errors.New("Unsupported URL: " + link)
	}
	return info, nil
}

func (y *tube) Download(ctx context.Context, link, _, dst string) error {
	y.mu.Lock()
	gate, broken := y.gates[link], y.broken[link]
	y.order = append(y.order, link)
	y.mu.Unlock()
	if gate != nil {
		if y.started != nil {
			y.started <- link
		}
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if broken {
		return errors.New("Video unavailable")
	}
	if y.hang[link] {
		y.started <- link
		<-ctx.Done()
		y.mu.Lock()
		y.stopped = append(y.stopped, link)
		y.mu.Unlock()
		return ctx.Err()
	}
	return os.WriteFile(dst, []byte("audio of "+link), 0o600)
}

func (y *tube) Pipe(context.Context, string, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("live")), nil
}

// read is how often a link was read.
func (y *tube) read() int {
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.reads
}

// downloaded is the letter of each link downloaded, in order.
func (y *tube) downloaded() string {
	y.mu.Lock()
	defer y.mu.Unlock()
	var s string
	for _, l := range y.order {
		s += l[len(l)-1:]
	}
	return s
}

func (y *tube) wasStopped() []string {
	y.mu.Lock()
	defer y.mu.Unlock()
	return slices.Clone(y.stopped)
}

const (
	song = "https://www.youtube.com/watch?v=song"
	slow = "https://www.youtube.com/watch?v=slow"
	list = "https://www.youtube.com/playlist?list=PL1"
)

type fixture struct {
	jobs   *linkjobs.Jobs
	router *router
	tube   *tube
	clock  *clock
}

// clock is a fake clock that only moves when told.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{router: &router{}, clock: &clock{now: time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)}, tube: &tube{
		infos: map[string]ytdlp.Info{
			song: {Type: "video", Title: "Song", ArtistName: "Band", Seconds: 200, WebpageURL: song},
			slow: {Type: "video", Title: "Slow", Seconds: 200, WebpageURL: slow},
			list: {Type: "playlist", Title: "Road trip", Entries: []ytdlp.Info{
				{URL: song, Title: "Song"}, {URL: slow, Title: "Slow"}, {URL: "https://www.youtube.com/watch?v=3", Title: "Three"},
			}},
		},
		hang:    map[string]bool{slow: true},
		started: make(chan string, 10),
	}}
	cache, err := streams.OpenCache(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	s := streams.New(streams.Options{Router: f.router, YTDLP: f.tube, Cache: cache})
	f.jobs = linkjobs.New(linkjobs.Options{Streams: s, Saves: &saver{}, Now: f.clock.Now})
	return f
}

// phases follows job until it ends and returns the phases it went
// through, in order.
func phases(t *testing.T, job *linkjobs.Job) []progress.Phase {
	t.Helper()
	var out []progress.Phase
	from := 0
	timeout := time.After(5 * time.Second)
	for {
		states, more := job.Since(from)
		from += len(states)
		for _, s := range states {
			out = append(out, s.Phase)
			if s.Phase.Ended() {
				return out
			}
		}
		select {
		case <-more:
		case <-timeout:
			t.Fatalf("the job didn't end; phases so far %q", out)
		}
	}
}

func TestAStreamJobReadsTheLinkThenFetchesTheFirstItem(t *testing.T) {
	f := newFixture(t)
	job := f.jobs.Stream(t.Context(), song, 3, linkjobs.TakePlaylists)
	got := phases(t, job)
	want := []progress.Phase{progress.Starting, progress.Reading, progress.Fetching, progress.Done}
	if !slices.Equal(got, want) {
		t.Errorf("phases = %q, want %q", got, want)
	}
	out, err := job.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Tracks) != 1 || out.Tracks[0].Title != "Song" || out.Tracks[0].Requester != 3 {
		t.Errorf("Tracks = %+v, want the Stream of Song for User 3", out.Tracks)
	}
	if s := job.State(); s.Owner != 3 || s.Link != song || s.Item != "Song" {
		t.Errorf("state = %+v, want User 3's job for the song, last fetching Song", s)
	}
}

func TestAJobThatWaitsForAnEgressSaysWhichFirst(t *testing.T) {
	f := newFixture(t)
	f.router.offline = make(chan struct{})
	job := f.jobs.Stream(t.Context(), song, 3, linkjobs.TakePlaylists)
	until(t, job, progress.WaitingForEgress)
	if s := job.State(); s.Egress != "Bob's" {
		t.Errorf("waiting for %q, want Bob's", s.Egress)
	}
	close(f.router.offline)
	got := phases(t, job)
	want := []progress.Phase{progress.Starting, progress.WaitingForEgress, progress.Reading, progress.Fetching, progress.Done}
	if !slices.Equal(got, want) {
		t.Errorf("phases = %q, want %q", got, want)
	}
}

func TestAPlaylistJobSaysItsNameAndItemCountWhenRead(t *testing.T) {
	f := newFixture(t)
	f.tube.hang = nil
	job := f.jobs.Stream(t.Context(), list, 3, linkjobs.TakePlaylists)
	var read []linkjobs.State
	for _, s := range all(t, job) {
		if s.Phase == progress.Reading && s.Playlist != "" {
			read = append(read, s)
		}
	}
	if len(read) != 1 || read[0].Playlist != "Road trip" || read[0].Items != 3 {
		t.Errorf("read the playlist as %+v, want Road trip with 3 items once", read)
	}
}

func TestCancellingAJobStopsYTDLPAndReleasesItsRoute(t *testing.T) {
	f := newFixture(t)
	job := f.jobs.Stream(t.Context(), slow, 3, linkjobs.TakePlaylists)
	<-f.tube.started
	if err := f.jobs.Cancel(job.ID(), 4, false); !errors.Is(err, linkjobs.ErrNotYours) {
		t.Errorf("another User's cancel: %v, want ErrNotYours", err)
	}
	if err := f.jobs.Cancel(job.ID(), 3, false); err != nil {
		t.Fatal(err)
	}
	got := phases(t, job)
	if got[len(got)-1] != progress.Cancelled {
		t.Errorf("phases = %q, want it cancelled", got)
	}
	if _, err := job.Wait(t.Context()); !errors.Is(err, context.Canceled) {
		t.Errorf("Wait: %v, want cancelled", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for f.router.stillOpen() != 0 || len(f.tube.wasStopped()) != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("after cancel: yt-dlp stopped %q, %d Routes open; want it stopped and none open", f.tube.wasStopped(), f.router.stillOpen())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, ok := f.jobs.Get(job.ID()); ok {
		t.Error("the cancelled job is still listed")
	}
}

func TestAnOwnerMayCancelAnyonesJob(t *testing.T) {
	f := newFixture(t)
	job := f.jobs.Stream(t.Context(), slow, 3, linkjobs.TakePlaylists)
	<-f.tube.started
	if err := f.jobs.Cancel(job.ID(), 1, true); err != nil {
		t.Fatal(err)
	}
	if _, err := job.Wait(t.Context()); !errors.Is(err, context.Canceled) {
		t.Errorf("Wait: %v, want cancelled", err)
	}
	if err := f.jobs.Cancel(job.ID(), 1, true); !errors.Is(err, linkjobs.ErrNoJob) {
		t.Errorf("cancel an ended job: %v, want ErrNoJob", err)
	}
}

func TestAJobThatFailsSaysWhy(t *testing.T) {
	f := newFixture(t)
	job := f.jobs.Stream(t.Context(), "https://example.com/nothing", 3, linkjobs.TakePlaylists)
	got := phases(t, job)
	if got[len(got)-1] != progress.Failed {
		t.Errorf("phases = %q, want it failed", got)
	}
	if _, err := job.Wait(t.Context()); err == nil || !strings.Contains(err.Error(), "Unsupported URL") {
		t.Errorf("Wait: %v, want yt-dlp's error", err)
	}
	if s := job.State(); s.Err == nil {
		t.Error("the failed job's state has no error")
	}
}

func TestEveryOneWhoFollowsAJobSeesItsWholeStory(t *testing.T) {
	f := newFixture(t)
	f.router.offline = make(chan struct{})
	job := f.jobs.Stream(t.Context(), song, 3, linkjobs.TakePlaylists)
	until(t, job, progress.WaitingForEgress)
	close(f.router.offline)
	first, second := phases(t, job), phases(t, job)
	if !slices.Equal(first, second) {
		t.Errorf("followers saw %q and %q, want the same", first, second)
	}
}

// until waits until job is in phase p.
func until(t *testing.T, job *linkjobs.Job, p progress.Phase) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		states, more := job.Since(0)
		if states[len(states)-1].Phase == p {
			return
		}
		select {
		case <-more:
		case <-timeout:
			t.Fatalf("the job never got to %s", p)
		}
	}
}

// all follows job until it ends and returns every state it was in.
func all(t *testing.T, job *linkjobs.Job) []linkjobs.State {
	t.Helper()
	if _, err := job.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	states, _ := job.Since(0)
	return states
}
