package instance_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestRepeatOneLoopsTheTrackAheadOfTheQueueUntilNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.SetRepeat(7, store.RepeatOne)
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "a"), 0), false)
		mustEnqueue(t, m, 7, item(tr(2, "b"), 0), false)
		mustEnqueue(t, m, 7, item(tr(3, "c"), 0), false)

		time.Sleep(2500 * time.Millisecond)
		synctest.Wait()
		if got, want := rec.list(), paths("a", "a", "a"); !slices.Equal(got, want) {
			t.Errorf("played %v, want %v: the Track loops ahead of the Queue", got, want)
		}
		if q := queued(m, 7); !equal(q, []int64{2, 3}) {
			t.Errorf("queue = %v, want [2 3] untouched", q)
		}

		// Next moves on and the mode stays: the next Track loops.
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		if got, want := rec.list(), paths("a", "a", "a", "b", "b"); !slices.Equal(got, want) {
			t.Errorf("after next: played %v, want %v", got, want)
		}
		if st := m.Status(7); st.Repeat != store.RepeatOne {
			t.Errorf("repeat = %q after next, want one", st.Repeat)
		}

		// Turned off, the Track plays out and the Queue goes on.
		m.SetRepeat(7, store.RepeatOff)
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if got, want := rec.list(), paths("a", "a", "a", "b", "b", "c"); !slices.Equal(got, want) {
			t.Errorf("after repeat off: played %v, want %v", got, want)
		}
	})
}

func TestEachLoopCountsAsAPlayButIsAnnouncedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInChat: true, NowPlayingInDescription: true})
		m, p := newManagerWithLibrary(t, l)
		m.SetRepeat(l.in.ID, store.RepeatOne)
		m.Connect(l.in.ID, cfg)
		synctest.Wait()
		s := p.Live()[0]

		if err := m.Play(l.in.ID, l.tracks[0]); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2500 * time.Millisecond)
		synctest.Wait()
		if n := l.playCount(t, 0); n != 3 {
			t.Errorf("play count = %d, want 3: one per loop", n)
		}
		if said := s.Said(); len(said) != 1 || said[0] != "Now playing: New Order – Blue Monday" {
			t.Errorf("said %q, want the Track announced once", said)
		}
		if d := s.Description(); d != "♪ New Order – Blue Monday" {
			t.Errorf("description = %q, want the looping Track", d)
		}
	})
}
