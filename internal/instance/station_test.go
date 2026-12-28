package instance_test

import (
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// opened records what an Instance opened: files it decoded, each a
// one-second tone, and links it streamed, each a ten-second tone.
type opened struct {
	mu      sync.Mutex
	files   []string
	streams []string
}

func (o *opened) decode(path string, _ time.Duration) (io.ReadCloser, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.files = append(o.files, path)
	return audiotest.Tone(50, 100), nil
}

func (o *opened) stream(url string) (io.ReadCloser, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.streams = append(o.streams, url)
	return audiotest.Tone(500, 100), nil
}

func (o *opened) got() (files, streams []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.files), slices.Clone(o.streams)
}

func newStreamingManager(t *testing.T) (*instance.Manager, *voicetest.Platform, *opened) {
	t.Helper()
	p := &voicetest.Platform{Channels: channels}
	o := &opened{}
	m := instance.NewManager(instance.Options{
		Platforms:  voice.Platforms{voice.TeamSpeak3: p},
		Backoff:    backoff,
		NewEncoder: audiotest.NewEncoderFunc(),
		Decode:     o.decode,
		Stream:     o.stream,
	})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p, o
}

var radio = instance.NewStation(store.Station{ID: 42, Name: "Radio Paradise", URL: "https://radio.example.org/live.mp3"})

func TestAStationPlaysLiveFromItsLink(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, o := newStreamingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()

		if err := m.Play(7, radio); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		files, streams := o.got()
		if len(files) != 0 || !slices.Equal(streams, []string{"https://radio.example.org/live.mp3"}) {
			t.Errorf("decoded files %v and streamed %v, want only the Station's link streamed", files, streams)
		}
		st := m.Status(7)
		if p := st.Playing; p == nil || !p.Station || p.ID != 42 || p.Title != "Radio Paradise" || st.Duration != 0 {
			t.Errorf("status = %+v, want the Station playing with no length", st)
		}
		time.Sleep(2 * time.Second)
		if err := m.SeekTo(7, 0); !errors.Is(err, instance.ErrNotSeekable) {
			t.Errorf("seek in a Station = %v, want ErrNotSeekable", err)
		}
	})
}

func TestAStationIsQueuedLikeATrack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, o := newStreamingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()

		song := tr(42, "Song")
		mustEnqueue(t, m, 7, item(song, 0), false)
		mustEnqueue(t, m, 7, item(radio, 0), false)
		synctest.Wait()
		// The Track with the Station's ID leaves the Library: the Station
		// stays queued.
		m.ForgetTrack(42)
		if q := m.Status(7).Queue; len(q) != 1 || !q[0].Track.Station {
			t.Fatalf("queue = %+v, want the Station", q)
		}

		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		if p := m.Status(7).Playing; p == nil || !p.Station {
			t.Errorf("playing %+v, want the Station after the Track", p)
		}
		if _, streams := o.got(); len(streams) != 1 {
			t.Errorf("streamed %v, want the Station's link", streams)
		}
	})
}
