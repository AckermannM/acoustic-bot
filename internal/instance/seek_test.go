package instance_test

import (
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// seekable decodes every Track as a minute of ramp, frame i at level i,
// from wherever it is asked to start, and counts the encoders started.
type seekable struct {
	mu       sync.Mutex
	encoders int
}

const minute = 3000 // frames

func (s *seekable) decode(_ string, from time.Duration) (io.ReadCloser, error) {
	return audiotest.RampFrom(int(from/audio.FrameDuration), minute), nil
}

func (s *seekable) newEncoder(int) (audio.Encoder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.encoders++
	return audiotest.NewEncoder(), nil
}

func newSeekingManager(t *testing.T) (*instance.Manager, *voicetest.Platform, *seekable) {
	t.Helper()
	p := &voicetest.Platform{Channels: channels}
	s := &seekable{}
	m := instance.NewManager(instance.Options{
		Platforms:  voice.Platforms{voice.TeamSpeak3: p},
		Backoff:    backoff,
		NewEncoder: s.newEncoder,
		Decode:     s.decode,
	})
	m.SetVolume(7, 100)
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p, s
}

var aMinute = instance.Track{ID: 42, Title: "A Minute", Path: "/blobs/ab12", Duration: time.Minute}

func TestSeekingRestartsTheDecoderAtTheTargetAndAudioGoesOnFromThere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, s := newSeekingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, aMinute); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)

		if err := m.SeekTo(7, 30*time.Second); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		after := m.Status(7)
		if got := position(after); !near(got, 30*time.Second) {
			t.Errorf("just after the seek: position %v, want 30s", got)
		}
		// The audio from before the seek is still on its way to the
		// Voice server; extrapolating from the first report allows for
		// that.
		time.Sleep(5 * time.Second)
		if got, want := position(after), position(m.Status(7)); !near(got, want) || want < 34*time.Second {
			t.Errorf("5 s later: extrapolated %v, measured %v; want them to agree, near 35s", got, want)
		}

		got := levels(p.Live()[0])
		jump := 0
		for jump < len(got) && got[jump] == int16(jump) {
			jump++
		}
		if jump < 100 || jump >= len(got) {
			t.Fatalf("the audio played %d frames from the start, of %d; want 2 s, then a jump", jump, len(got))
		}
		for i, l := range got[jump:] {
			if l != int16(1500+i) {
				t.Fatalf("frame %d after the seek has level %d, want %d: the audio goes on from 30 s", i, l, 1500+i)
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.encoders != 1 {
			t.Errorf("%d encoders started, want the one that keeps running", s.encoders)
		}
	})
}

func TestSeekingNeedsSomethingSeekablePlaying(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newSeekingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.SeekTo(7, time.Second); !errors.Is(err, instance.ErrNothingPlaying) {
			t.Errorf("seek with nothing playing = %v, want ErrNothingPlaying", err)
		}

		live := instance.Track{ID: 44, Title: "Radio", Path: "/blobs/ef56", Live: true}
		if err := m.Play(7, live); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		if err := m.SeekBy(7, -time.Second); !errors.Is(err, instance.ErrNotSeekable) {
			t.Errorf("seek in live audio = %v, want ErrNotSeekable", err)
		}
		time.Sleep(time.Second)
		got := levels(p.Live()[0])
		for i, l := range got {
			if l != int16(i) {
				t.Fatalf("frame %d has level %d, want %d: the live audio plays on untouched", i, l, i)
			}
		}
		if st := m.Status(7); st.Playing == nil || !near(position(st), 3*time.Second) {
			t.Errorf("status = %+v, want the live audio 3 s in", st)
		}
	})
}

func TestSeekingBelowZeroStartsOverAndPastTheEndPlaysTheNextQueueItem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newSeekingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, instance.QueueItem{Track: aMinute}, false)
		next := instance.Track{ID: 43, Title: "Next", Path: "/blobs/cd34", Duration: time.Minute}
		mustEnqueue(t, m, 7, instance.QueueItem{Track: next}, false)
		time.Sleep(2 * time.Second)

		if err := m.SeekBy(7, -10*time.Second); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Playing.ID != 42 || !near(position(st), 0) {
			t.Errorf("after seeking 10 s back from 2 s: status = %+v, want the Track from 0", st)
		}
		time.Sleep(time.Second)
		got := levels(p.Live()[0])
		restart := 1
		for restart < len(got) && got[restart] == got[restart-1]+1 {
			restart++
		}
		if restart >= len(got) || got[restart] != 0 {
			t.Errorf("the audio didn't start over at 0: %d frames played, frame %d at level %d", len(got), restart, got[min(restart, len(got)-1)])
		}

		if err := m.SeekBy(7, 2*time.Minute); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Playing == nil || st.Playing.ID != 43 || len(st.Queue) != 0 || !near(position(st), 0) {
			t.Errorf("after seeking past the end: status = %+v, want the next Queue item from 0", st)
		}
		if err := m.SeekTo(7, time.Minute); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Playing != nil {
			t.Errorf("after seeking to the end of the last Track: playing %+v, want nothing", st.Playing)
		}
	})
}

func TestSeekingPastTheEndOfATrackOfUnknownLengthActsLikeNextEvenWithRepeatOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newSeekingManager(t)
		m.SetRepeat(7, store.RepeatOne)
		m.Connect(7, cfg)
		synctest.Wait()
		unknown := instance.Track{ID: 42, Title: "Unknown", Path: "/blobs/ab12"}
		mustEnqueue(t, m, 7, instance.QueueItem{Track: unknown}, false)
		next := instance.Track{ID: 43, Title: "Next", Path: "/blobs/cd34"}
		mustEnqueue(t, m, 7, instance.QueueItem{Track: next}, false)
		time.Sleep(2 * time.Second)

		if err := m.SeekTo(7, 2*time.Minute); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		if st := m.Status(7); st.Playing == nil || st.Playing.ID != 43 || len(st.Queue) != 0 {
			t.Errorf("after seeking past the end: status = %+v, want the next Queue item, not the Track looping", st)
		}

		// Seeking within it, it ends on its own a second later and loops.
		if err := m.SeekTo(7, 59*time.Second); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if st := m.Status(7); st.Playing == nil || st.Playing.ID != 43 || position(st) > time.Second {
			t.Errorf("after it ended: status = %+v, want it looping from the start", st)
		}

		// Past the end of the last Track, nothing plays.
		if err := m.SeekBy(7, 5*time.Minute); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		if st := m.Status(7); st.Playing != nil {
			t.Errorf("after seeking past the end of the last Track: playing %+v, want nothing", st.Playing)
		}
	})
}

func TestSeekingWhilePausedStaysPausedAtTheTargetAndResumesFromThere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newSeekingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, aMinute); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		if err := m.Pause(7); err != nil {
			t.Fatal(err)
		}
		// What was already on its way to the Voice server arrives.
		time.Sleep(time.Second)
		synctest.Wait()
		sess := p.Live()[0]
		held := len(sess.Audio())

		if err := m.SeekTo(7, 30*time.Second); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		st := m.Status(7)
		if !st.Paused || st.Playing == nil || st.Position != 30000 {
			t.Errorf("status after seeking while paused = %+v, want paused at 30000 ms", st)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := len(sess.Audio()); n != held {
			t.Errorf("the Voice server got %d frames after seeking while paused, want none", n-held)
		}
		if later := m.Status(7); !later.Paused || later.Position != 30000 {
			t.Errorf("status a minute later = %+v, want still paused at 30000 ms", later)
		}

		if err := m.Resume(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		got := levels(sess)[held:]
		if len(got) == 0 {
			t.Fatal("no audio after resuming")
		}
		for i, l := range got {
			if l != int16(1500+i) {
				t.Fatalf("frame %d after resuming has level %d, want %d: the audio goes on from 30 s", i, l, 1500+i)
			}
		}
	})
}

func TestTheTrackAfterASeekStartsAtZeroWithItsOwnDuration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const fiveMinutes = 15000 // frames
		m := instance.NewManager(instance.Options{
			Platforms:  voice.Platforms{voice.TeamSpeak3: &voicetest.Platform{Channels: channels}},
			Backoff:    backoff,
			NewEncoder: func(int) (audio.Encoder, error) { return audiotest.NewEncoder(), nil },
			Decode: func(_ string, from time.Duration) (io.ReadCloser, error) {
				return audiotest.RampFrom(int(from/audio.FrameDuration), fiveMinutes), nil
			},
		})
		m.SetVolume(7, 100)
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		m.Connect(7, cfg)
		synctest.Wait()
		w := m.Watch()
		defer w.Close()

		long := instance.Track{ID: 42, Title: "Long", Path: "/blobs/ab12", Duration: 5 * time.Minute}
		short := instance.Track{ID: 43, Title: "Short", Path: "/blobs/cd34", Duration: 2*time.Minute + 26*time.Second}
		longer := instance.Track{ID: 44, Title: "Longer", Path: "/blobs/ef56", Duration: 6 * time.Minute}
		for _, c := range []struct {
			name   string
			to     instance.Track
			change func() error
		}{
			{"play a shorter Track now", short, func() error { return m.Play(7, short) }},
			{"next to a longer Track", longer, func() error {
				mustEnqueue(t, m, 7, instance.QueueItem{Track: longer}, false)
				return m.Next(7)
			}},
		} {
			if err := m.Play(7, long); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			if err := m.SeekTo(7, 4*time.Minute+45*time.Second); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			if got := position(m.Status(7)); got < 4*time.Minute+45*time.Second || got > 4*time.Minute+46*time.Second {
				t.Fatalf("%s: 1 s after seeking to 4:45: position %v", c.name, got)
			}
			w.Changed()

			if err := c.change(); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if got := changed(t, w); !slices.Equal(got, []int64{7}) {
				t.Errorf("%s: changed %v, want [7]", c.name, got)
			}
			st := m.Status(7)
			if st.Playing == nil || st.Playing.ID != c.to.ID || st.Position != 0 || st.Duration != c.to.Duration.Milliseconds() {
				t.Errorf("%s: status = %+v, want Track %d at 0 of %d ms", c.name, st, c.to.ID, c.to.Duration.Milliseconds())
			}
			if st.PositionAt.Before(time.Now()) {
				t.Errorf("%s: positionAt %v, want it no earlier than now (%v)", c.name, st.PositionAt, time.Now())
			}
			// positionAt allows for the last of the Track before, still on
			// its way to the Voice server.
			time.Sleep(2 * time.Second)
			if got, want := position(st), position(m.Status(7)); !near(got, want) || want < time.Second {
				t.Errorf("%s: 2 s later, extrapolated %v, measured %v; want them to agree", c.name, got, want)
			}
		}
	})
}
