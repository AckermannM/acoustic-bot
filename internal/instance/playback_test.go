package instance_test

import (
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// sources hands out audiotest sources by path and remembers them.
type sources struct {
	mu   sync.Mutex
	made map[string]*audiotest.Source
	new  func() *audiotest.Source
}

func (s *sources) decode(path string, _ time.Duration) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.new()
	s.made[path] = src
	return src, nil
}

func (s *sources) get(path string) *audiotest.Source {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.made[path]
}

func newPlayingManager(t *testing.T, src func() *audiotest.Source) (*instance.Manager, *voicetest.Platform, *sources) {
	t.Helper()
	p := &voicetest.Platform{Channels: channels}
	s := &sources{made: map[string]*audiotest.Source{}, new: src}
	m := instance.NewManager(instance.Options{
		Platforms:  voice.Platforms{voice.TeamSpeak3: p},
		Backoff:    backoff,
		NewEncoder: audiotest.NewEncoderFunc(),
		Decode:     s.decode,
	})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p, s
}

var track = instance.Track{ID: 42, Title: "A Tone", Path: "/blobs/ab12"}

// levels returns the level of each audio frame the session received.
func levels(s *voicetest.Session) []int16 {
	var out []int16
	for _, f := range s.Audio() {
		out = append(out, int16(binary.LittleEndian.Uint16(f.Data)))
	}
	return out
}

func TestAConnectedInstancePlaysATrack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, s := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(100, 1000) })
		m.SetVolume(7, 100)
		m.Connect(7, cfg)
		synctest.Wait()

		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Playing == nil || st.Playing.ID != 42 || st.Playing.Title != "A Tone" {
			t.Errorf("status = %+v, want playing track 42", st)
		}
		time.Sleep(time.Minute)
		synctest.Wait()

		got := levels(p.Live()[0])
		if len(got) < 100 || got[0] != 1000 || got[99] != 1000 {
			t.Errorf("the session got %d frames, want the track's 100 at level 1000", len(got))
		}
		if st := m.Status(7); st.Playing != nil {
			t.Errorf("status after the track = %+v, want nothing playing", st)
		}
		if !s.get(track.Path).Closed() {
			t.Error("the decoder wasn't closed")
		}
	})
}

func TestPlaybackPausesWhileReconnectingAndResumesAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Ramp(500) })
		m.SetVolume(7, 100)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)

		first := p.Live()[0]
		first.Drop(errors.New("connection timed out"))
		synctest.Wait()
		if st := m.Status(7); st.State != instance.Reconnecting || st.Playing == nil {
			t.Errorf("status = %+v, want reconnecting with the track still on", st)
		}
		time.Sleep(time.Minute)
		synctest.Wait()

		if st := m.Status(7); st.State != instance.Connected {
			t.Fatalf("status = %+v, want connected again", st)
		}
		got := append(levels(first), levels(p.Live()[0])...)
		for i := range 500 {
			if got[i] != int16(i) {
				t.Fatalf("frame %d has level %d, want %d: the track resumes where it paused", i, got[i], i)
			}
		}
	})
}

func TestVolumeIsPerInstanceAndChangesWhilePlaying(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(500, 1000) })
		m.SetVolume(7, 50)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		m.SetVolume(7, 20)
		time.Sleep(time.Minute)
		synctest.Wait()

		got := levels(p.Live()[0])
		// Volume is in decibels: 100 % is full scale, each percent less
		// is 0.5 dB quieter. 1000 at −25 dB is 56; at −40 dB, 10.
		if got[0] != 56 || got[499] != 10 {
			t.Errorf("levels first %d, last %d; want 56 at 50 %%, then 10 at 20 %%", got[0], got[499])
		}
		m.SetVolume(7, 0)
		m.SetVolume(8, 100) // another Instance's volume doesn't matter
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		// Mid-track, past the frames made before the change.
		if got := levels(p.Live()[0]); got[len(got)-100] != 0 {
			t.Errorf("level at 0 %% = %d, want silence", got[len(got)-100])
		}
	})
}

func TestAnInstanceThatIsNotRunningCantPlay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(10, 1) })
		if err := m.Play(7, track); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("Play = %v, want ErrNotConnected", err)
		}
		if err := m.Stop(7); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("Stop = %v, want ErrNotConnected", err)
		}
	})
}

func TestStopAndDisconnectEndPlayback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, s := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 1) })
		m.Connect(7, cfg)
		synctest.Wait()

		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if err := m.Stop(7); err != nil {
			t.Fatal(err)
		}
		if st := m.Status(7); st.Playing != nil || !s.get(track.Path).Closed() {
			t.Errorf("after Stop: status = %+v, source closed = %v", st, s.get(track.Path).Closed())
		}

		other := instance.Track{ID: 43, Title: "Other", Path: "/blobs/cd34"}
		if err := m.Play(7, other); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if err := m.Disconnect(t.Context(), 7); err != nil {
			t.Fatal(err)
		}
		if st := m.Status(7); st.Playing != nil || !s.get(other.Path).Closed() {
			t.Errorf("after Disconnect: status = %+v, source closed = %v", st, s.get(other.Path).Closed())
		}
	})
}
