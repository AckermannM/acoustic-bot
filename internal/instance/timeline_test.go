package instance_test

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
)

// position is where the Instance's status says playback is now, as a
// client extrapolates it.
func position(st instance.Status) time.Duration {
	at := time.Duration(st.Position) * time.Millisecond
	if !st.Paused && st.State == instance.Connected && st.Playing != nil {
		at += time.Since(st.PositionAt)
	}
	return at
}

// near reports whether got is within a few frames' time of want: the
// audio in flight between the mixer and the Voice server.
func near(got, want time.Duration) bool {
	d := got - want
	return d > -400*time.Millisecond && d < 400*time.Millisecond
}

func TestTheStatusSaysHowFarIntoTheTrackPlaybackIs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(3000, 1) })
		m.Connect(7, cfg)
		synctest.Wait()
		long := track
		long.Duration = time.Minute
		if err := m.Play(7, long); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		st := m.Status(7)
		if st.Duration != 60000 || st.Paused || !near(position(st), 0) {
			t.Errorf("at the start: status = %+v, want position 0 of 60000 ms, not paused", st)
		}

		time.Sleep(10 * time.Second)
		if got := position(m.Status(7)); !near(got, 10*time.Second) {
			t.Errorf("after 10 s: position %v, want 10s", got)
		}
	})
}

func TestThePositionHoldsWhileReconnectingAndRestartsForTheNextTrack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(3000, 1) })
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)

		p.Live()[0].Drop(errors.New("connection timed out"))
		synctest.Wait()
		held := m.Status(7)
		if !near(position(held), 5*time.Second) {
			t.Errorf("when the connection dropped: position %v, want 5s", position(held))
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if st := m.Status(7); st.State != instance.Reconnecting || position(st) != position(held) {
			t.Errorf("while reconnecting: status = %+v, want the position held at %v", st, position(held))
		}

		time.Sleep(9 * time.Second) // back 2 s after the drop, then 8 s more
		if st := m.Status(7); st.State != instance.Connected || !near(position(st), position(held)+8*time.Second) {
			t.Errorf("after reconnecting: status = %+v, want playing on from %v", st, position(held))
		}

		other := instance.Track{ID: 43, Title: "Other", Path: "/blobs/cd34"}
		if err := m.Play(7, other); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Playing.ID != 43 || !near(position(st), 0) || st.Duration != 0 {
			t.Errorf("the next Track: status = %+v, want it at 0 with an unknown duration", st)
		}
		time.Sleep(2 * time.Second)
		if got := position(m.Status(7)); !near(got, 2*time.Second) {
			t.Errorf("2 s into the next Track: position %v, want 2s", got)
		}
	})
}

func TestNothingPlayingHasNoPosition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(50, 1) })
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		if st := m.Status(7); st.Playing != nil || st.Position != 0 || st.Duration != 0 {
			t.Errorf("after the Track: status = %+v, want no position", st)
		}
	})
}
