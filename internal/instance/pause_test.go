package instance_test

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestPauseHoldsTheAudioAndResumeContinuesWithTheNextSample(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, s := newPlayingManager(t, func() *audiotest.Source { return audiotest.Ramp(500) })
		m.SetVolume(7, 100)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)

		if err := m.Pause(7); err != nil {
			t.Fatal(err)
		}
		// What was already on its way to the Voice server still arrives.
		time.Sleep(time.Second)
		synctest.Wait()
		sess := p.Live()[0]
		held := len(sess.Audio())
		st := m.Status(7)
		if !st.Paused || st.Playing == nil || st.Playing.ID != track.ID {
			t.Errorf("status while paused = %+v, want the Track paused", st)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := len(sess.Audio()); n != held {
			t.Errorf("the Voice server got %d frames during a minute's pause, want none", n-held)
		}
		if later := m.Status(7); later.Position != st.Position || !near(time.Duration(st.Position)*time.Millisecond, time.Duration(held)*20*time.Millisecond) {
			t.Errorf("position %d ms then %d ms while paused, want it held at %d frames' worth", st.Position, later.Position, held)
		}
		if s.get(track.Path).Closed() {
			t.Error("pausing closed the source; it should be held")
		}

		if err := m.Resume(7); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Paused {
			t.Errorf("status after resume = %+v, want not paused", st)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		got := levels(sess)
		if len(got) < 500 {
			t.Fatalf("the Voice server got %d frames in all, want the Track's 500", len(got))
		}
		for i := range 500 {
			if got[i] != int16(i) {
				t.Fatalf("frame %d has level %d, want %d: resume continues with the next sample", i, got[i], i)
			}
		}
	})
}

func TestAPauseSurvivesAReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Ramp(500) })
		m.SetVolume(7, 100)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		if err := m.Pause(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		first := p.Live()[0]
		first.Drop(errors.New("connection timed out"))
		time.Sleep(time.Minute)
		synctest.Wait()

		st := m.Status(7)
		if st.State != instance.Connected || !st.Paused || st.Playing == nil {
			t.Fatalf("status after reconnecting = %+v, want connected and still paused", st)
		}
		second := p.Live()[0]
		if n := len(second.Audio()); n != 0 {
			t.Errorf("the new connection got %d frames while paused, want none", n)
		}

		if err := m.Resume(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		got := append(levels(first), levels(second)...)
		for i := range 500 {
			if got[i] != int16(i) {
				t.Fatalf("frame %d has level %d, want %d: the Track resumes where it paused", i, got[i], i)
			}
		}
	})
}

func TestQueueingWaitsWhilePausedAndNextPlayNowAndStopEndThePause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlaylistManager(t, nil)
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "a"), 0), false)
		synctest.Wait()
		if err := m.Pause(7); err != nil {
			t.Fatal(err)
		}

		// Added to a paused Instance, a Track waits in the Queue.
		mustEnqueue(t, m, 7, item(tr(2, "b"), 0), false)
		mustEnqueue(t, m, 7, item(tr(3, "c"), 0), false)
		time.Sleep(time.Minute)
		synctest.Wait()
		if st := m.Status(7); !st.Paused || playing(m, 7) != 1 || !equal(queued(m, 7), []int64{2, 3}) {
			t.Fatalf("after queueing while paused: status = %+v, want 1 paused with 2 and 3 queued", st)
		}

		// Next ends the pause and plays.
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Paused || playing(m, 7) != 2 {
			t.Errorf("after next: status = %+v, want 2 playing", st)
		}

		// So does play now.
		if err := m.Pause(7); err != nil {
			t.Fatal(err)
		}
		if err := m.Play(7, tr(4, "d")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Paused || playing(m, 7) != 4 {
			t.Errorf("after play now: status = %+v, want 4 playing", st)
		}

		// Stop ends it, and nothing is left to resume.
		if err := m.Pause(7); err != nil {
			t.Fatal(err)
		}
		if err := m.Stop(7); err != nil {
			t.Fatal(err)
		}
		if st := m.Status(7); st.Paused || st.Playing != nil {
			t.Errorf("after stop: status = %+v, want nothing paused or playing", st)
		}
		if err := m.Resume(7); !errors.Is(err, instance.ErrNotPaused) {
			t.Errorf("Resume after stop = %v, want ErrNotPaused", err)
		}
		if err := m.Pause(7); !errors.Is(err, instance.ErrNothingPlaying) {
			t.Errorf("Pause with nothing playing = %v, want ErrNothingPlaying", err)
		}
		if !equal(queued(m, 7), []int64{3}) {
			t.Errorf("queue = %v, want [3] still waiting", queued(m, 7))
		}
	})
}

func TestTheDescriptionShowsAPausedTrack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInChat: true, NowPlayingInDescription: true})
		m, p := newManagerWithLibrary(t, l)
		m.Connect(l.in.ID, cfg)
		synctest.Wait()
		s := p.Live()[0]
		if err := m.Play(l.in.ID, l.tracks[0]); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()

		if err := m.Pause(l.in.ID); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if d := s.Description(); d != "⏸ New Order – Blue Monday" {
			t.Errorf("description while paused = %q, want the Track marked paused", d)
		}
		if err := m.SeekTo(l.in.ID, 500*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if d := s.Description(); d != "⏸ New Order – Blue Monday" {
			t.Errorf("description after seeking while paused = %q, want the Track still marked paused", d)
		}
		if err := m.Resume(l.in.ID); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if d := s.Description(); d != "♪ New Order – Blue Monday" {
			t.Errorf("description after resuming = %q, want the Track playing", d)
		}
		if said := s.Said(); len(said) != 1 {
			t.Errorf("said %q, want the Track announced once: pause and resume don't announce", said)
		}
		if n := l.playCount(t, 0); n != 1 {
			t.Errorf("play count = %d, want 1: resuming isn't a play", n)
		}
	})
}

func TestTheDescriptionNoLongerShowsAPauseAfterNextPlayNowOrStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInDescription: true})
		m, p := newManagerWithLibrary(t, l)
		id := l.in.ID
		m.Connect(id, cfg)
		synctest.Wait()
		s := p.Live()[0]
		// paused pauses what plays and checks the description says so.
		paused := func(want string) {
			t.Helper()
			if err := m.Pause(id); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if d := s.Description(); d != want {
				t.Fatalf("description while paused = %q, want %q", d, want)
			}
		}

		mustEnqueue(t, m, id, item(l.tracks[0], 0), false)
		mustEnqueue(t, m, id, item(l.tracks[1], 0), false)
		synctest.Wait()
		paused("⏸ New Order – Blue Monday")
		if err := m.Next(id); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if d := s.Description(); d != "♪ Untitled" {
			t.Errorf("description after next = %q, want the next Track playing", d)
		}

		paused("⏸ Untitled")
		if err := m.Play(id, l.tracks[0]); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if d := s.Description(); d != "♪ New Order – Blue Monday" {
			t.Errorf("description after play now = %q, want that Track playing", d)
		}

		paused("⏸ New Order – Blue Monday")
		if err := m.Stop(id); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if d := s.Description(); d != "" {
			t.Errorf("description after stop = %q, want it cleared", d)
		}

		// Next with nothing left ends the pause too, and clears it.
		if err := m.Play(id, l.tracks[1]); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		paused("⏸ Untitled")
		if err := m.Next(id); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st, d := m.Status(id), s.Description(); st.Paused || st.Playing != nil || d != "" {
			t.Errorf("after next with an empty Queue: status = %+v, description %q; want nothing playing and it cleared", st, d)
		}
	})
}
