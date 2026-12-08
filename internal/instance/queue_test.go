package instance_test

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
)

func tr(id int64, title string) instance.Track {
	return instance.Track{ID: id, Title: title, Path: "/blobs/" + title}
}

func item(t instance.Track, by int64) instance.QueueItem {
	return instance.QueueItem{Track: t, Adder: instance.Adder{AddedBy: by}}
}

func mustEnqueue(t *testing.T, m *instance.Manager, id int64, it instance.QueueItem, front bool) {
	t.Helper()
	if _, err := m.Enqueue(id, it, front); err != nil {
		t.Fatal(err)
	}
}

// queued returns the Track IDs in the Instance's Queue, in order.
func queued(m *instance.Manager, id int64) []int64 {
	var out []int64
	for _, it := range m.Status(id).Queue {
		out = append(out, it.Track.ID)
	}
	return out
}

func playing(m *instance.Manager, id int64) int64 {
	if p := m.Status(id).Playing; p != nil {
		return p.ID
	}
	return 0
}

func equal(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestTheQueuePlaysInOrderAfterTheCurrentTrack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Each Track is 50 frames: one second.
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(50, 100) })
		m.Connect(7, cfg)
		synctest.Wait()

		a, b, c := tr(1, "a"), tr(2, "b"), tr(3, "c")
		for _, x := range []instance.Track{a, b, c} {
			if _, err := m.Enqueue(7, item(x, 0), false); err != nil {
				t.Fatal(err)
			}
		}
		synctest.Wait()
		if got := playing(m, 7); got != 1 {
			t.Fatalf("playing %d, want the first queued Track to start at once", got)
		}
		if got := queued(m, 7); !equal(got, []int64{2, 3}) {
			t.Fatalf("queue = %v, want [2 3]", got)
		}

		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		if got := playing(m, 7); got != 2 {
			t.Fatalf("after the first ends: playing %d, want 2", got)
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if got, q := playing(m, 7), queued(m, 7); got != 0 || len(q) != 0 {
			t.Errorf("after all: playing %d, queue %v; want nothing", got, q)
		}
	})
}

func TestAddToFrontPutsAnItemAtPositionOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		for _, x := range []instance.Track{tr(1, "a"), tr(2, "b"), tr(3, "c")} {
			if _, err := m.Enqueue(7, item(x, 0), false); err != nil {
				t.Fatal(err)
			}
		}
		pos, err := m.Enqueue(7, item(tr(4, "d"), 0), true)
		if err != nil {
			t.Fatal(err)
		}
		if pos != 1 {
			t.Errorf("position = %d, want 1", pos)
		}
		if got := queued(m, 7); !equal(got, []int64{4, 2, 3}) {
			t.Errorf("queue = %v, want [4 2 3]", got)
		}
	})
}

func TestNextSkipsToTheNextQueueItem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, s := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "a"), 0), false)
		mustEnqueue(t, m, 7, item(tr(2, "b"), 0), false)

		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := playing(m, 7); got != 2 || !s.get("/blobs/a").Closed() {
			t.Errorf("after next: playing %d, want 2 with the first closed", got)
		}
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		if got := playing(m, 7); got != 0 {
			t.Errorf("next with an empty Queue: playing %d, want nothing", got)
		}
	})
}

func TestQueueItemsAreReorderedAndRemoved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "playing"), 0), false)
		var ids []int64
		for i, by := range []int64{10, 20, 10} {
			if _, err := m.Enqueue(7, item(tr(int64(i+2), "x"), by), false); err != nil {
				t.Fatal(err)
			}
		}
		for _, it := range m.Status(7).Queue {
			ids = append(ids, it.ID)
		}

		if err := m.MoveInQueue(7, ids[2], 1); err != nil {
			t.Fatal(err)
		}
		if got := queued(m, 7); !equal(got, []int64{4, 2, 3}) {
			t.Errorf("after moving to 1: queue = %v, want [4 2 3]", got)
		}
		// A position past the end means the end.
		if err := m.MoveInQueue(7, ids[0], 9); err != nil {
			t.Fatal(err)
		}
		if got := queued(m, 7); !equal(got, []int64{4, 3, 2}) {
			t.Errorf("after moving past the end: queue = %v, want [4 3 2]", got)
		}
		if err := m.RemoveFromQueue(7, ids[1]); err != nil {
			t.Fatal(err)
		}
		if got := queued(m, 7); !equal(got, []int64{4, 2}) {
			t.Errorf("after remove: queue = %v, want [4 2]", got)
		}
		if err := m.RemoveFromQueue(7, 9999); !errors.Is(err, instance.ErrNoSuchItem) {
			t.Errorf("removing a missing item = %v, want ErrNoSuchItem", err)
		}
	})
}

func TestTheQueueSurvivesAReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "a"), 0), false)
		mustEnqueue(t, m, 7, item(tr(2, "b"), 0), false)

		p.Live()[0].Drop(errors.New("connection timed out"))
		time.Sleep(time.Minute)
		synctest.Wait()
		if st := m.Status(7); st.State != instance.Connected || playing(m, 7) != 1 || !equal(queued(m, 7), []int64{2}) {
			t.Errorf("after reconnecting: %+v, want playing 1 with [2] queued", st)
		}
	})
}

func TestAnInstanceThatIsNotRunningHasNoQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(10, 1) })
		if _, err := m.Enqueue(7, item(tr(1, "a"), 0), false); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("Enqueue = %v, want ErrNotConnected", err)
		}
		if err := m.Next(7); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("Next = %v, want ErrNotConnected", err)
		}
	})
}

func TestSeveralItemsAreQueuedInTheirOrderAtTheEndOrAtTheFront(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		items := func(ids ...int64) []instance.QueueItem {
			var out []instance.QueueItem
			for _, id := range ids {
				out = append(out, item(tr(id, "x"), 0))
			}
			return out
		}

		pos, err := m.EnqueueAll(7, items(1, 2, 3), false)
		if err != nil {
			t.Fatal(err)
		}
		if pos != 0 || playing(m, 7) != 1 || !equal(queued(m, 7), []int64{2, 3}) {
			t.Fatalf("into an idle Instance: position %d, playing %d, queue %v; want 1 playing, [2 3] queued", pos, playing(m, 7), queued(m, 7))
		}
		if pos, err = m.EnqueueAll(7, items(4, 5), true); err != nil || pos != 1 {
			t.Fatalf("at the front: position %d, %v; want 1", pos, err)
		}
		if pos, err = m.EnqueueAll(7, items(6), false); err != nil || pos != 5 {
			t.Fatalf("at the end: position %d, %v; want 5", pos, err)
		}
		if got := queued(m, 7); !equal(got, []int64{4, 5, 2, 3, 6}) {
			t.Errorf("queue = %v, want [4 5 2 3 6]", got)
		}
		ids := map[int64]bool{}
		for _, it := range m.Status(7).Queue {
			ids[it.ID] = true
		}
		if len(ids) != 5 {
			t.Errorf("queue item IDs %v, want each its own", ids)
		}
	})
}

func TestClearQueueRemovesEveryUpcomingItemAndPlaysOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, s := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		for _, x := range []instance.Track{tr(1, "a"), tr(2, "b"), tr(3, "c")} {
			mustEnqueue(t, m, 7, item(x, 0), false)
		}
		synctest.Wait()
		w := m.Watch()
		defer w.Close()

		n, err := m.ClearQueue(7)
		if err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Errorf("cleared %d, want 2", n)
		}
		synctest.Wait()
		if got, q := playing(m, 7), queued(m, 7); got != 1 || len(q) != 0 || s.get("/blobs/a").Closed() {
			t.Errorf("after clearing: playing %d, queue %v; want 1 playing on and nothing queued", got, q)
		}
		select {
		case <-w.C():
			if got := w.Changed(); !slices.Equal(got, []int64{7}) {
				t.Errorf("after clearing = %v, want [7]", got)
			}
		default:
			t.Error("clearing told no Watcher")
		}
		if n, err := m.ClearQueue(7); n != 0 || err != nil {
			t.Errorf("clearing an empty Queue = %d, %v; want 0, nil", n, err)
		}
		if _, err := m.ClearQueue(8); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("clearing an Instance that isn't running = %v, want ErrNotConnected", err)
		}
	})
}
