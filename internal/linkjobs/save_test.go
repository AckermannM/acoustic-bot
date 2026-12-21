package linkjobs_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/blob"
	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// queue is a fake Queue of the Instances: it records what a save tells
// it, with the length of the save's Playlist at each Track saved.
type queue struct {
	db *store.Store

	mu     sync.Mutex
	placed []instance.Track
	told   []string
}

func (q *queue) place(pending []instance.Track) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.placed = append(q.placed, pending...)
	q.told = append(q.told, fmt.Sprintf("placed %d", len(pending)))
	return nil
}

func (q *queue) Saved(job int64, link string, t instance.Track) {
	p, _ := q.db.PlaylistBySourceURL(context.Background(), road)
	q.mu.Lock()
	defer q.mu.Unlock()
	q.told = append(q.told, fmt.Sprintf("saved %d %s as %s, Playlist of %d", job, name(link), t.Path, p.Length))
}

func (q *queue) Unpend(job int64, link string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.told = append(q.told, fmt.Sprintf("unpend %d %s", job, name(link)))
}

func (q *queue) ForgetPending(job int64, keep string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.told = append(q.told, fmt.Sprintf("forget %d but %q", job, name(keep)))
}

func (q *queue) got() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.told)
}

// road is a playlist of four items, a to d; home one of two, e and f.
const (
	road = "https://www.youtube.com/playlist?list=PLroad"
	home = "https://www.youtube.com/playlist?list=PLhome"
)

func track(n string) string { return "https://www.youtube.com/watch?v=" + n }

// name is the letter of an item's link.
func name(link string) string {
	if link == "" {
		return ""
	}
	return link[len(link)-1:]
}

type saveFixture struct {
	jobs   *linkjobs.Jobs
	db     *store.Store
	tube   *tube
	queue  *queue
	router *router
	user   store.User
	off    atomic.Bool
}

func newSaveFixture(t *testing.T) *saveFixture {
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
	items := func(names ...string) []ytdlp.Info {
		var entries []ytdlp.Info
		for _, n := range names {
			entries = append(entries, ytdlp.Info{URL: track(n), Title: "Item " + n, Uploader: "Band", Seconds: 60})
		}
		return entries
	}
	f := &saveFixture{db: db, user: user, queue: &queue{db: db}, router: &router{}, tube: &tube{
		infos: map[string]ytdlp.Info{
			road: {Type: "playlist", Title: "Road trip", WebpageURL: road, Entries: items("a", "b", "c", "d")},
			home: {Type: "playlist", Title: "Home", WebpageURL: home, Entries: items("e", "f")},
		},
		gates:   map[string]chan struct{}{},
		started: make(chan string, 10),
		broken:  map[string]bool{},
		hang:    map[string]bool{},
	}}
	d := downloads.New(downloads.Options{
		Store: db, Blobs: blobs, Router: f.router, YTDLP: f.tube, Dir: filepath.Join(dir, "downloads"),
		Probe:    func(context.Context, string) (audio.Info, error) { return audio.Info{Duration: time.Minute}, nil },
		Features: func(context.Context, feature.ID) (bool, error) { return !f.off.Load(), nil },
	})
	f.jobs = linkjobs.New(linkjobs.Options{Saves: d, Queue: f.queue, Playable: func(t store.Track) (instance.Track, error) {
		return instance.NewTrack(t, "/blobs/"+name(t.SourceURL)), nil
	}})
	return f
}

var creator = access.NewSet(access.DownloadToLibrary, access.PlaylistsCreate)

// gate holds the download of item n until the returned func is called.
func (f *saveFixture) gate(n string) func() {
	c := make(chan struct{})
	f.tube.mu.Lock()
	f.tube.gates[track(n)] = c
	f.tube.mu.Unlock()
	return func() { close(c) }
}

// downloading waits until the gated download of item n started.
func (f *saveFixture) downloading(t *testing.T, n string) {
	t.Helper()
	for {
		select {
		case link := <-f.tube.started:
			if link == track(n) {
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("item %s never started downloading", n)
		}
	}
}

// confirmed starts a save of road, offered, and confirms it on a request
// that has ended by the time the save runs.
func (f *saveFixture) confirmed(t *testing.T) *linkjobs.Job {
	t.Helper()
	job := f.jobs.Save(t.Context(), road, f.user.ID, creator, linkjobs.OfferPlaylists, nil)
	if out, err := job.Wait(t.Context()); err != nil || out.Offer == nil {
		t.Fatalf("lookup = %+v, %v; want an offer", out, err)
	}
	request, done := context.WithCancel(t.Context())
	if _, err := f.jobs.Confirm(context.WithoutCancel(request), job.ID(), f.user.ID, linkjobs.Save, f.queue.place); err != nil {
		t.Fatal(err)
	}
	done()
	return job
}

func (f *saveFixture) ended(t *testing.T, job *linkjobs.Job) (linkjobs.Outcome, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	out, err := job.Wait(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("the save didn't end")
	}
	return out, err
}

func TestAConfirmedPlaylistSaveQueuesEveryItemAsPendingAndSavesThemInOrderInTheBackground(t *testing.T) {
	f := newSaveFixture(t)
	job := f.confirmed(t)
	out, err := f.ended(t, job)
	if err != nil {
		t.Fatal(err)
	}
	f.queue.mu.Lock()
	placed := slices.Clone(f.queue.placed)
	f.queue.mu.Unlock()
	if len(placed) != 4 {
		t.Fatalf("placed %+v, want the 4 items", placed)
	}
	for i, p := range placed {
		n := string(rune('a' + i))
		if p.Pending != job.ID() || p.URL != track(n) || p.Title != "Item "+n || p.Artist != "Band" || p.Duration != time.Minute || p.Requester != f.user.ID {
			t.Errorf("pending item %d = %+v, want item %s of job %d", i, p, n, job.ID())
		}
	}
	id := job.ID()
	want := []string{
		"placed 4",
		fmt.Sprintf("saved %d a as /blobs/a, Playlist of 1", id),
		fmt.Sprintf("saved %d b as /blobs/b, Playlist of 2", id),
		fmt.Sprintf("saved %d c as /blobs/c, Playlist of 3", id),
		fmt.Sprintf("saved %d d as /blobs/d, Playlist of 4", id),
		fmt.Sprintf("forget %d but %q", id, ""),
	}
	if got := f.queue.got(); !slices.Equal(got, want) {
		t.Errorf("the Queue heard %q, want %q", got, want)
	}
	if !out.Queued || out.Saved.Added != 4 || len(out.Saved.Tracks) != 4 || out.Saved.Playlist == nil || out.Saved.Playlist.Name != "Road trip" {
		t.Errorf("outcome = %+v, want 4 Tracks saved and queued by the save", out)
	}
	if s := job.State(); s.Phase != progress.Done || s.Saved != 4 || s.Total != 4 {
		t.Errorf("final state = %+v, want done, 4 of 4 saved", s)
	}
}

func TestAPlaylistSavedSkippingItsVideoAddsItToThePlaylistButQueuesTheRest(t *testing.T) {
	f := newSaveFixture(t)
	// Play & save saved item b, from a link that named it and the playlist.
	f.tube.infos[track("b")] = ytdlp.Info{Type: "video", Title: "Item b", Uploader: "Band", Seconds: 60, WebpageURL: track("b")}
	if _, err := f.ended(t, f.jobs.Save(t.Context(), track("b"), f.user.ID, creator, linkjobs.TakePlaylists, nil)); err != nil {
		t.Fatal(err)
	}
	played := "https://www.youtube.com/watch?v=b&list=PLroad&index=2"
	job := f.jobs.Save(t.Context(), road, f.user.ID, creator, linkjobs.OfferPlaylists.Skipping(played), nil)
	out, err := job.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if o := out.Offer; o == nil || o.Items != 4 || o.Count != 3 || o.Skipped != 1 {
		t.Fatalf("offer = %+v, want 4 items, 3 to save and queue, 1 skipped", o)
	}
	if _, err := f.jobs.Confirm(t.Context(), job.ID(), f.user.ID, linkjobs.Save, f.queue.place); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ended(t, job); err != nil {
		t.Fatal(err)
	}
	f.queue.mu.Lock()
	var placed []string
	for _, p := range f.queue.placed {
		placed = append(placed, name(p.URL))
	}
	f.queue.mu.Unlock()
	if !slices.Equal(placed, []string{"a", "c", "d"}) {
		t.Errorf("queued %q, want the playlist but b, in order", placed)
	}
	if p, err := f.db.PlaylistBySourceURL(t.Context(), road); err != nil || p.Length != 4 {
		t.Errorf("Playlist = %+v, %v; want all 4 items, b too", p, err)
	}
	if got := f.tube.downloaded(); got != "bacd" {
		t.Errorf("downloaded %q, want b once, then the rest", got)
	}
}

func TestThePlaylistExistsBeforeTheFirstItemIsSaved(t *testing.T) {
	f := newSaveFixture(t)
	release := f.gate("a")
	job := f.confirmed(t)
	until(t, job, progress.Saving)
	p, err := f.db.PlaylistBySourceURL(t.Context(), road)
	if err != nil || p.Length != 0 || p.Name != "Road trip" {
		t.Errorf("Playlist = %+v, %v; want Road trip, empty, from the start", p, err)
	}
	if s := job.State(); s.Saved != 0 || s.Total != 4 || s.Name != "Road trip" {
		t.Errorf("state = %+v, want saving Road trip, 0 of 4", s)
	}
	release()
	if _, err := f.ended(t, job); err != nil {
		t.Fatal(err)
	}
}

func TestAPendingItemThatComesUpWaitsForItsDownloadAndSaysItDownloads(t *testing.T) {
	f := newSaveFixture(t)
	release := f.gate("a")
	job := f.confirmed(t)
	until(t, job, progress.Saving)
	// The save reports Saving before it takes a off the line; until a is
	// downloading, b coming up would rightly go first.
	f.downloading(t, "a")

	var mu sync.Mutex
	var heard []progress.Phase
	ctx := progress.With(t.Context(), func(r progress.Report) {
		mu.Lock()
		heard = append(heard, r.Phase)
		mu.Unlock()
	})
	type got struct {
		t   instance.Track
		err error
	}
	c := make(chan got, 1)
	go func() {
		tr, err := f.jobs.AwaitPending(ctx, instance.Track{Pending: job.ID(), URL: track("b"), Title: "Item b"})
		c <- got{tr, err}
	}()
	time.Sleep(20 * time.Millisecond)
	select {
	case g := <-c:
		t.Fatalf("item b gave %+v before it was saved", g)
	default:
	}
	release()
	g := <-c
	if g.err != nil || g.t.Path != "/blobs/b" || g.t.Title != "Item b" {
		t.Errorf("item b = %+v, %v; want its Track", g.t, g.err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(heard) == 0 || heard[0] != progress.Fetching {
		t.Errorf("heard %q, want it fetching (downloading) at once", heard)
	}
}

func TestAPlaylistItemThatFailsLeavesTheQueueAndIsCounted(t *testing.T) {
	f := newSaveFixture(t)
	f.tube.broken[track("b")] = true
	job := f.confirmed(t)
	out, err := f.ended(t, job)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.queue.got(), fmt.Sprintf("unpend %d b", job.ID())) {
		t.Errorf("the Queue heard %q, want b unpended", f.queue.got())
	}
	if out.Saved.Failed != 1 || len(out.Saved.Tracks) != 3 {
		t.Errorf("outcome = %+v, want 3 saved and 1 failed", out.Saved)
	}
	if s := job.State(); s.Failed != 1 || s.Saved != 3 {
		t.Errorf("final state = %+v, want 3 saved, 1 failed", s)
	}
	if _, err := f.jobs.AwaitPending(t.Context(), instance.Track{Pending: job.ID(), URL: track("b")}); err == nil {
		t.Error("waiting for the failed item gave no error")
	}
}

func TestCancellingASaveDropsItsRemainingPendingItemsAndKeepsWhatWasSaved(t *testing.T) {
	f := newSaveFixture(t)
	release := f.gate("b")
	defer release()
	job := f.confirmed(t)
	f.downloading(t, "b")
	if err := f.jobs.Cancel(job.ID(), f.user.ID, false); err != nil {
		t.Fatal(err)
	}
	out, err := f.ended(t, job)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Wait: %v, want cancelled", err)
	}
	id := job.ID()
	want := []string{"placed 4", fmt.Sprintf("saved %d a as /blobs/a, Playlist of 1", id), fmt.Sprintf("forget %d but %q", id, "")}
	if got := f.queue.got(); !slices.Equal(got, want) {
		t.Errorf("the Queue heard %q, want %q", got, want)
	}
	if len(out.Saved.Tracks) != 1 {
		t.Errorf("outcome = %+v, want item a saved", out.Saved)
	}
	if p, _ := f.db.PlaylistBySourceURL(t.Context(), road); p.Length != 1 {
		t.Errorf("Playlist of %d, want item a kept in it", p.Length)
	}
	if _, err := f.jobs.AwaitPending(t.Context(), instance.Track{Pending: id, URL: track("c")}); err == nil {
		t.Error("waiting for an item the cancel dropped gave no error")
	}
}

// switchedOffWhile switches downloading links off, as an Owner would,
// while the save job downloads item n, and returns how it ended.
func (f *saveFixture) switchedOffWhile(t *testing.T, n string) (*linkjobs.Job, linkjobs.Outcome) {
	t.Helper()
	f.tube.hang[track(n)] = true
	job := f.confirmed(t)
	f.downloading(t, n)
	f.off.Store(true)
	f.jobs.StopSaves()
	out, err := f.ended(t, job)
	if err != nil {
		t.Fatalf("the save ended with %v, want it stopped, not failed or cancelled", err)
	}
	if got := f.tube.wasStopped(); !slices.Equal(got, []string{track(n)}) {
		t.Errorf("yt-dlp stopped for %q, want item %s's download stopped", got, n)
	}
	if f.router.stillOpen() != 0 {
		t.Errorf("%d Routes open, want the download's released", f.router.stillOpen())
	}
	return job, out
}

func TestSwitchingDownloadingOffStopsASaveLikeACancel(t *testing.T) {
	f := newSaveFixture(t)
	job, out := f.switchedOffWhile(t, "b")
	id := job.ID()
	want := []string{"placed 4", fmt.Sprintf("saved %d a as /blobs/a, Playlist of 1", id), fmt.Sprintf("forget %d but %q", id, "")}
	if got := f.queue.got(); !slices.Equal(got[:3], want) {
		t.Errorf("the Queue heard %q, want %q", got, want)
	}
	if len(out.Saved.Tracks) != 1 || out.Saved.Stopped != 3 {
		t.Errorf("outcome = %+v, want a saved, 3 stopped", out.Saved)
	}
	if s := job.State(); s.Phase != progress.Done || s.Stopped != 3 || !s.Off {
		t.Errorf("final state = %+v, want done, 3 stopped as downloading links went off", s)
	}
}

func TestSwitchingDownloadingOffDuringTheLastItemStillSaysWhy(t *testing.T) {
	f := newSaveFixture(t)
	job, _ := f.switchedOffWhile(t, "d")
	if s := job.State(); s.Phase != progress.Done || s.Saved != 3 || !s.Off {
		t.Errorf("final state = %+v, want done, 3 saved, stopped as downloading links went off", s)
	}
}

func TestADownloaderSwitchedOffBetweenItemsStopsTheSaveToo(t *testing.T) {
	f := newSaveFixture(t)
	release := f.gate("b")
	job := f.confirmed(t)
	f.downloading(t, "b")
	f.off.Store(true)
	release()
	out, err := f.ended(t, job)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Saved.Tracks) != 2 || out.Saved.Stopped != 2 {
		t.Errorf("outcome = %+v, want a and b saved, 2 not started", out.Saved)
	}
	if got := f.queue.got(); got[len(got)-1] != fmt.Sprintf("forget %d but %q", job.ID(), "") {
		t.Errorf("the Queue heard %q, want the rest forgotten", got)
	}
}
