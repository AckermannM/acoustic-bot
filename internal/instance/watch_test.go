package instance_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
)

// changed waits for the Watcher's next signal and returns what changed.
func changed(t *testing.T, w interface {
	C() <-chan struct{}
	Changed() []int64
}) []int64 {
	t.Helper()
	select {
	case <-w.C():
		got := w.Changed()
		slices.Sort(got)
		return got
	case <-time.After(time.Hour):
		t.Fatal("no change came")
		return nil
	}
}

func TestAWatcherHearsOfEveryChangeOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(50, 100) })
		w := m.Watch()
		defer w.Close()

		other := cfg
		other.Address = "ts.example.com"
		m.Connect(7, cfg)
		m.Connect(8, other)
		synctest.Wait()
		if got := changed(t, w); !slices.Equal(got, []int64{7, 8}) {
			t.Errorf("after connecting = %v, want both Instances, once each", got)
		}

		mustEnqueue(t, m, 7, item(tr(1, "a"), 0), false)
		mustEnqueue(t, m, 7, item(tr(2, "b"), 0), false)
		synctest.Wait()
		if got := changed(t, w); !slices.Equal(got, []int64{7}) {
			t.Errorf("after queueing = %v, want [7]", got)
		}
		// The first Track ends on its own after a second.
		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		if got := changed(t, w); !slices.Equal(got, []int64{7}) {
			t.Errorf("when a Track ends = %v, want [7]", got)
		}
		if p := playing(m, 7); p != 2 {
			t.Errorf("playing %d, want 2", p)
		}

		m.SetVolume(8, 10)
		if got := changed(t, w); !slices.Equal(got, []int64{8}) {
			t.Errorf("after a volume change = %v, want [8]", got)
		}
		m.Changed(9)
		if got := changed(t, w); !slices.Equal(got, []int64{9}) {
			t.Errorf("after Changed(9) = %v, want [9]", got)
		}
	})
}
