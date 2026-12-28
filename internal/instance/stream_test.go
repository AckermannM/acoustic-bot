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
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// links records the Streams an Instance opened, and from where, and the
// ones it was told come next; each Stream is a one-second tone.
type links struct {
	mu       sync.Mutex
	opened   []string
	from     []time.Duration
	upcoming []string
}

func (l *links) open(_ context.Context, t instance.Track, from time.Duration) (io.ReadCloser, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.opened = append(l.opened, t.URL)
	l.from = append(l.from, from)
	return audiotest.Tone(50, 100), nil
}

func (l *links) next(t instance.Track) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.upcoming = append(l.upcoming, t.URL)
}

func (l *links) got() (opened []string, from []time.Duration, upcoming []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.opened), slices.Clone(l.from), slices.Clone(l.upcoming)
}

func newLinkManager(t *testing.T) (*instance.Manager, *links) {
	t.Helper()
	l := &links{}
	o := &opened{}
	m := instance.NewManager(instance.Options{
		Platforms:  voice.Platforms{voice.TeamSpeak3: &voicetest.Platform{Channels: channels}},
		Backoff:    backoff,
		NewEncoder: audiotest.NewEncoderFunc(),
		Decode:     o.decode,
		Stream:     o.stream,
		OpenStream: l.open,
		Upcoming:   l.next,
	})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, l
}

func stream(link, title string) instance.Track {
	return instance.Track{Stream: true, URL: link, Title: title, Duration: time.Second, Requester: 3}
}

func TestAStreamPlaysFromItsLinkAndSeeksInIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, l := newLinkManager(t)
		m.Connect(7, cfg)
		synctest.Wait()

		if err := m.Play(7, stream("https://youtu.be/a", "A")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		st := m.Status(7)
		if p := st.Playing; p == nil || !p.Stream || p.Title != "A" || st.Duration != 1000 {
			t.Fatalf("status = %+v, want the Stream playing", st)
		}
		if err := m.SeekTo(7, 500*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		opened, from, _ := l.got()
		if !slices.Equal(opened, []string{"https://youtu.be/a", "https://youtu.be/a"}) || from[1] != 500*time.Millisecond {
			t.Errorf("opened %v from %v, want the link, then again from 0.5 s", opened, from)
		}
	})
}

func TestTheStreamThatPlaysNextIsAnnouncedAhead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, l := newLinkManager(t)
		m.Connect(7, cfg)
		synctest.Wait()

		mustEnqueue(t, m, 7, item(stream("https://youtu.be/a", "A"), 0), false)
		mustEnqueue(t, m, 7, item(stream("https://youtu.be/b", "B"), 0), false)
		mustEnqueue(t, m, 7, item(stream("https://youtu.be/c", "C"), 0), false)
		synctest.Wait()
		if _, _, up := l.got(); !slices.Equal(up, []string{"https://youtu.be/b"}) {
			t.Errorf("upcoming = %v, want B once it is next", up)
		}
		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		if _, _, up := l.got(); !slices.Equal(up, []string{"https://youtu.be/b", "https://youtu.be/c"}) {
			t.Errorf("upcoming = %v, want C once B plays", up)
		}
	})
}

func TestTheStreamBehindAnItemThatLeftTheQueueIsFetchedAhead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, l := newLinkManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(stream("https://youtu.be/a", "A"), 0), false)
		mustEnqueue(t, m, 7, item(tr(1, "Song"), 0), false)
		mustEnqueue(t, m, 7, item(stream("https://youtu.be/b", "B"), 0), false)
		m.ForgetTrack(1)
		if _, _, up := l.got(); !slices.Equal(up, []string{"https://youtu.be/b"}) {
			t.Errorf("upcoming = %v, want B once it is next", up)
		}
	})
}

func TestAStreamIsNeverForgottenAsATrack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _ := newLinkManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "Song"), 0), false)
		// A Stream has no Track ID: 0.
		mustEnqueue(t, m, 7, item(stream("https://youtu.be/a", "A"), 0), false)
		m.ForgetTrack(0)
		m.RenameTrack(0, "Renamed", "")
		if q := m.Status(7).Queue; len(q) != 1 || q[0].Track.Title != "A" {
			t.Errorf("queue = %+v, want the Stream as it was", q)
		}
	})
}

func TestForgettingStreamsEmptiesThemFromEveryQueueWhileThePlayingOneFinishes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, l := newLinkManager(t)
		other := cfg
		other.Address = "ts.example.com"
		m.Connect(7, cfg)
		m.Connect(8, other)
		synctest.Wait()
		if err := m.Play(7, stream("https://youtu.be/a", "A")); err != nil {
			t.Fatal(err)
		}
		mustEnqueue(t, m, 7, item(stream("https://youtu.be/b", "B"), 0), false)
		mustEnqueue(t, m, 7, item(tr(1, "Song"), 0), false)
		mustEnqueue(t, m, 8, item(tr(2, "Other"), 0), false)
		mustEnqueue(t, m, 8, item(stream("https://youtu.be/c", "C"), 0), false)
		m.SetRepeat(7, store.RepeatOne)
		synctest.Wait()

		m.ForgetStreams()
		if q := m.Status(7).Queue; len(q) != 1 || q[0].Track.Title != "Song" {
			t.Errorf("Instance 7 queue = %+v, want only the Track", q)
		}
		if q := m.Status(8).Queue; len(q) != 0 {
			t.Errorf("Instance 8 queue = %+v, want it empty", q)
		}
		if p := m.Status(7).Playing; p == nil || p.Title != "A" {
			t.Errorf("playing %+v, want A to play on", p)
		}
		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		if p := m.Status(7).Playing; p == nil || p.Title != "Song" {
			t.Errorf("after A ended: playing %+v, want the Track, not A again", p)
		}
		if opened, _, _ := l.got(); !slices.Equal(opened, []string{"https://youtu.be/a"}) {
			t.Errorf("opened %v, want only A, once", opened)
		}
	})
}

func TestWithoutAWayToOpenStreamsAStreamDoesntStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newStreamingManager(t)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, stream("https://youtu.be/a", "A")); err == nil || errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("Play = %v, want a failure to open the Stream", err)
		}
	})
}
