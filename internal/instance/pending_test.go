package instance_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// saves stands in for the playlist saves pending items wait for: a wait
// tells that the item downloads, then waits until the test sends its
// outcome on ready. It records the items it was told come next, too.
type saves struct {
	ready chan error

	mu       sync.Mutex
	waited   []string
	upcoming []string
}

func (s *saves) next(t instance.Track) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.upcoming = append(s.upcoming, t.Title)
}

func (s *saves) toldNext() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.upcoming)
}

func (s *saves) await(ctx context.Context, t instance.Track) (instance.Track, error) {
	s.mu.Lock()
	s.waited = append(s.waited, t.URL)
	s.mu.Unlock()
	progress.Tell(ctx, progress.Report{Phase: progress.Fetching, Item: t.Title})
	select {
	case err := <-s.ready:
		if err != nil {
			return instance.Track{}, err
		}
		return saved(t), nil
	case <-ctx.Done():
		return instance.Track{}, ctx.Err()
	}
}

// saved is the Library Track a pending item becomes.
func saved(t instance.Track) instance.Track {
	return instance.Track{ID: 90, Title: t.Title, Artist: t.Artist, Path: "/blobs/" + t.Title, Duration: time.Second}
}

func newPendingManager(t *testing.T) (*instance.Manager, *saves, *voicetest.Platform) {
	t.Helper()
	s := &saves{ready: make(chan error)}
	p := &voicetest.Platform{Channels: channels}
	m := instance.NewManager(instance.Options{
		Platforms:    voice.Platforms{voice.TeamSpeak3: p},
		Backoff:      backoff,
		NewEncoder:   audiotest.NewEncoderFunc(),
		Decode:       func(string, time.Duration) (io.ReadCloser, error) { return audiotest.Tone(50, 100), nil },
		AwaitPending: s.await,
		Upcoming:     s.next,
	})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, s, p
}

// pending is a pending item of the save job 5, from link.
func pending(link, title string) instance.QueueItem {
	return instance.QueueItem{Track: instance.Track{Pending: 5, URL: link, Title: title, Artist: "Band", Duration: time.Second, Requester: 3}}
}

func TestAPendingItemThatComesUpIsBufferingUntilItIsDownloaded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, s, _ := newPendingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()

		if _, err := m.EnqueueAll(7, []instance.QueueItem{pending("https://x/a", "A"), pending("https://x/b", "B")}, false); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		st := m.Status(7)
		if p := st.Playing; p == nil || p.Title != "A" || p.Pending != 5 {
			t.Fatalf("playing %+v, want the pending item A", p)
		}
		if b := st.Buffering; b == nil || b.Reason != instance.BufferDownloading {
			t.Fatalf("buffering = %+v, want downloading", b)
		}
		if len(st.Queue) != 1 || st.Queue[0].Track.Pending != 5 {
			t.Errorf("Queue = %+v, want B, pending", st.Queue)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if later := m.Status(7); later.Position != st.Position {
			t.Errorf("position moved from %d to %d while downloading", st.Position, later.Position)
		}

		m.Saved(5, "https://x/a", saved(instance.Track{Title: "A", Artist: "Band"}))
		s.ready <- nil
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		st = m.Status(7)
		if p := st.Playing; p == nil || p.ID != 90 || p.Pending != 0 {
			t.Errorf("playing %+v, want the Track A became", p)
		}
		if st.Buffering != nil || st.Position == 0 {
			t.Errorf("buffering %+v at %d ms, want it playing on", st.Buffering, st.Position)
		}
	})
}

func TestAPendingItemBecomesItsTrackInTheQueueOnceSaved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPendingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "Now"), 1), false)
		mustEnqueue(t, m, 7, pending("https://x/a", "A"), false)
		mustEnqueue(t, m, 7, pending("https://x/b", "B"), false)

		m.Saved(5, "https://x/b", saved(instance.Track{Title: "B"}))
		synctest.Wait()
		q := m.Status(7).Queue
		if len(q) != 2 || q[0].Track.Pending != 5 || q[1].Track.ID != 90 || q[1].Track.Pending != 0 || q[1].Track.Title != "B" {
			t.Errorf("Queue = %+v, want A pending, then B's Track", q)
		}
	})
}

func TestAPendingItemThatFailsLeavesTheQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPendingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "Now"), 1), false)
		mustEnqueue(t, m, 7, pending("https://x/a", "A"), false)
		mustEnqueue(t, m, 7, pending("https://x/b", "B"), false)

		m.Unpend(5, "https://x/a")
		synctest.Wait()
		if q := m.Status(7).Queue; len(q) != 1 || q[0].Track.Title != "B" {
			t.Errorf("Queue = %+v, want only B", q)
		}
	})
}

func TestForgettingASavesPendingItemsKeepsTheOneItDownloads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPendingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "Now"), 1), false)
		mustEnqueue(t, m, 7, pending("https://x/a", "A"), false)
		mustEnqueue(t, m, 7, item(tr(2, "Mine"), 1), false)
		mustEnqueue(t, m, 7, pending("https://x/b", "B"), false)
		other := pending("https://x/c", "C")
		other.Track.Pending = 6
		mustEnqueue(t, m, 7, other, false)

		m.ForgetPending(5, "https://x/a")
		synctest.Wait()
		q := m.Status(7).Queue
		if len(q) != 3 || q[0].Track.Title != "A" || q[1].Track.Title != "Mine" || q[2].Track.Title != "C" {
			t.Errorf("Queue = %+v, want A (downloading), Mine and another save's C", q)
		}
	})
}

func TestAPendingItemThatFailsWhilePlayingIsSkipped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, s, _ := newPendingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, pending("https://x/a", "A"), false)
		mustEnqueue(t, m, 7, item(tr(2, "Next"), 1), false)
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()

		s.ready <- errors.New("Video unavailable")
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		if p := m.Status(7).Playing; p == nil || p.Title != "Next" {
			t.Errorf("playing %+v, want Next after A failed", p)
		}
	})
}

func TestAPendingItemThatComesUpNextIsAnnouncedAhead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, s, _ := newPendingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "Now"), 1), false)
		mustEnqueue(t, m, 7, pending("https://x/a", "A"), false)
		mustEnqueue(t, m, 7, pending("https://x/b", "B"), false)
		mustEnqueue(t, m, 7, pending("https://x/c", "C"), false)
		if got := s.toldNext(); !slices.Equal(got, []string{"A"}) {
			t.Errorf("told %q come next, want A", got)
		}

		q := m.Status(7).Queue
		if err := m.MoveInQueue(7, q[2].ID, 1); err != nil {
			t.Fatal(err)
		}
		if got := s.toldNext(); !slices.Equal(got, []string{"A", "C"}) {
			t.Errorf("told %q come next, want C once moved to the front", got)
		}
		m.Unpend(5, "https://x/c")
		if got := s.toldNext(); !slices.Equal(got, []string{"A", "C", "A"}) {
			t.Errorf("told %q come next, want A again once C left the Queue", got)
		}
	})
}
