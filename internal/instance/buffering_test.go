package instance_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// fetcher opens Streams whose audio isn't fetched yet, as the Streamer
// does: the first read tells why it waits, then waits until the test
// sends on ready, nil for the audio (a one-second tone) or the fetch's
// failure.
type fetcher struct {
	why   []progress.Report
	ready chan error
}

func newFetcher(why ...progress.Report) *fetcher {
	return &fetcher{why: why, ready: make(chan error)}
}

func (f *fetcher) open(ctx context.Context, _ instance.Track, _ time.Duration) (io.ReadCloser, error) {
	return &unfetched{f: f, ctx: ctx, closed: make(chan struct{})}, nil
}

type unfetched struct {
	f      *fetcher
	ctx    context.Context
	closed chan struct{}
	src    io.Reader
	err    error
}

func (u *unfetched) Read(b []byte) (int, error) {
	if u.src == nil && u.err == nil {
		for _, r := range u.f.why {
			progress.Tell(u.ctx, r)
		}
		select {
		case u.err = <-u.f.ready:
		case <-u.closed:
			u.err = errors.New("closed")
		}
		if u.err == nil {
			u.src = audiotest.Tone(50, 100)
		}
	}
	if u.err != nil {
		return 0, u.err
	}
	return u.src.Read(b)
}

func (u *unfetched) Close() error {
	select {
	case <-u.closed:
	default:
		close(u.closed)
	}
	return nil
}

// newBufferingManager is a Manager whose Streams open through f, and
// whose Tracks are one-second tones. st, if not nil, is its database.
func newBufferingManager(t *testing.T, f *fetcher, st *store.Store) (*instance.Manager, *voicetest.Platform) {
	t.Helper()
	p := &voicetest.Platform{Channels: channels}
	o := instance.Options{
		Platforms:  voice.Platforms{voice.TeamSpeak3: p},
		Backoff:    backoff,
		NewEncoder: audiotest.NewEncoderFunc(),
		Decode:     func(string, time.Duration) (io.ReadCloser, error) { return audiotest.Tone(50, 100), nil },
		OpenStream: f.open,
	}
	if st != nil {
		o.Store = st
	}
	m := instance.NewManager(o)
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p
}

var fetching = progress.Report{Phase: progress.Fetching, Item: "A"}

func TestAStreamWhoseAudioIsntFetchedYetIsBufferingWithoutMovingOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFetcher(fetching)
		m, _ := newBufferingManager(t, f, nil)
		m.Connect(7, cfg)
		synctest.Wait()

		if err := m.Play(7, stream("https://youtu.be/a", "A")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		st := m.Status(7)
		if p := st.Playing; p == nil || p.Title != "A" {
			t.Fatalf("playing %+v, want A", p)
		}
		if b := st.Buffering; b == nil || *b != (instance.Buffering{Reason: instance.BufferFetching}) {
			t.Fatalf("buffering = %+v, want fetching", b)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if later := m.Status(7); later.Position != st.Position || later.Buffering == nil {
			t.Errorf("after 2 s: position %d, buffering %+v; want still %d, buffering", later.Position, later.Buffering, st.Position)
		}

		f.ready <- nil
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		st = m.Status(7)
		if st.Buffering != nil {
			t.Errorf("buffering = %+v once the audio started, want none", st.Buffering)
		}
		if st.Position <= 0 || st.Playing == nil || st.Playing.Title != "A" {
			t.Errorf("playing %+v at %d ms, want A moving on", st.Playing, st.Position)
		}
	})
}

func TestAStreamWaitingForAnEgressIsBufferingAndNamesIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFetcher(fetching, progress.Report{Phase: progress.WaitingForEgress, Egress: "Home PC", Wait: 10 * time.Minute})
		m, _ := newBufferingManager(t, f, nil)
		m.Connect(7, cfg)
		synctest.Wait()

		if err := m.Play(7, stream("https://youtu.be/a", "A")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		want := instance.Buffering{Reason: instance.BufferWaitingForEgress, Egress: "Home PC"}
		if b := m.Status(7).Buffering; b == nil || *b != want {
			t.Errorf("buffering = %+v, want %+v", b, want)
		}
	})
}

func TestAStreamWhoseFetchFailsIsSkipped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFetcher(fetching)
		m, _ := newBufferingManager(t, f, nil)
		m.Connect(7, cfg)
		synctest.Wait()

		if err := m.Play(7, stream("https://youtu.be/a", "A")); err != nil {
			t.Fatal(err)
		}
		mustEnqueue(t, m, 7, item(tr(1, "Song"), 0), false)
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		f.ready <- errors.New("HTTP Error 403")
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		st := m.Status(7)
		if p := st.Playing; p == nil || p.Title != "Song" || st.Buffering != nil {
			t.Errorf("playing %+v, buffering %+v; want the next item, not buffering", p, st.Buffering)
		}
	})
}

func TestTheDescriptionSaysWhyAStreamIsBufferingWithoutAWordInChat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInChat: true, NowPlayingInDescription: true})
		f := newFetcher(fetching)
		m, p := newBufferingManager(t, f, l.db)
		m.Connect(l.in.ID, cfg)
		synctest.Wait()
		s := p.Live()[0]

		if err := m.Play(l.in.ID, stream("https://youtu.be/a", "A")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		if d := s.Description(); d != "Fetching A …" {
			t.Errorf("description = %q, want the buffering text", d)
		}

		f.ready <- nil
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		if d := s.Description(); d != "♪ A" {
			t.Errorf("description = %q once the audio started, want now playing", d)
		}
		if said := s.Said(); len(said) != 1 || said[0] != "Now playing: A" {
			t.Errorf("said %q, want only now playing", said)
		}
	})
}

func TestTheDescriptionNamesTheEgressAStreamWaitsFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInDescription: true})
		f := newFetcher(progress.Report{Phase: progress.WaitingForEgress, Egress: "Home PC"})
		m, p := newBufferingManager(t, f, l.db)
		m.Connect(l.in.ID, cfg)
		synctest.Wait()

		if err := m.Play(l.in.ID, stream("https://youtu.be/a", "A")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		if d := p.Live()[0].Description(); d != "Waiting for Egress Home PC …" {
			t.Errorf("description = %q, want the Egress named", d)
		}
	})
}

func TestBufferingStaysOutOfTheDescriptionWhenNowPlayingIsntThere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInChat: true})
		f := newFetcher(fetching)
		m, p := newBufferingManager(t, f, l.db)
		m.Connect(l.in.ID, cfg)
		synctest.Wait()

		if err := m.Play(l.in.ID, stream("https://youtu.be/a", "A")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		s := p.Live()[0]
		if d := s.Description(); d != "" {
			t.Errorf("description = %q, want it untouched", d)
		}
		f.ready <- nil
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		if d, said := s.Description(), s.Said(); d != "" || len(said) != 1 {
			t.Errorf("description %q, said %q; want no description and only now playing", d, said)
		}
	})
}
