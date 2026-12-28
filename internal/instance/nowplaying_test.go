package instance_test

import (
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// library is a Host database with one Instance and two Tracks.
type library struct {
	db     *store.Store
	in     store.Instance
	tracks []instance.Track
}

func newLibrary(t *testing.T, set store.InstanceSettings) *library {
	t.Helper()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Now()
	u, err := db.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	set.Name, set.Nickname, set.ServerAddress, set.CommandPrefix = "Lounge", "DJ Bot", "ts.example.org", "!"
	in, err := db.CreateInstance(ctx, set, store.InstanceIdentity{Secret: "s"}, now)
	if err != nil {
		t.Fatal(err)
	}
	l := &library{db: db, in: in}
	for _, m := range []store.TrackMeta{{Title: "Blue Monday", Artist: "New Order"}, {Title: "Untitled"}} {
		st, err := db.CreateTrack(ctx, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", 0, m, u.ID, now)
		if err != nil {
			t.Fatal(err)
		}
		l.tracks = append(l.tracks, instance.NewTrack(st, "/blobs/"+m.Title))
	}
	return l
}

func (l *library) playCount(t *testing.T, i int) int64 {
	t.Helper()
	st, err := l.db.Track(t.Context(), l.tracks[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	return st.PlayCount
}

func newManagerWithLibrary(t *testing.T, l *library) (*instance.Manager, *voicetest.Platform) {
	t.Helper()
	p := &voicetest.Platform{Channels: channels}
	m := instance.NewManager(instance.Options{
		Platforms:  voice.Platforms{voice.TeamSpeak3: p},
		Backoff:    backoff,
		Store:      l.db,
		NewEncoder: audiotest.NewEncoderFunc(),
		// One second of audio per Track.
		Decode: func(string, time.Duration) (io.ReadCloser, error) { return audiotest.Tone(50, 100), nil },
	})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p
}

func TestAStartingTrackIsAnnouncedAndCounted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInChat: true, NowPlayingInDescription: true})
		m, p := newManagerWithLibrary(t, l)
		m.Connect(l.in.ID, cfg)
		synctest.Wait()
		s := p.Live()[0]

		if _, err := m.Enqueue(l.in.ID, item(l.tracks[0], 0), false); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Enqueue(l.in.ID, item(l.tracks[1], 0), false); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if said := s.Said(); len(said) != 1 || said[0] != "Now playing: New Order – Blue Monday" {
			t.Errorf("said %q, want the first Track announced", said)
		}
		if d := s.Description(); d != "♪ New Order – Blue Monday" {
			t.Errorf("description = %q, want the first Track", d)
		}

		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		if said := s.Said(); len(said) != 2 || said[1] != "Now playing: Untitled" {
			t.Errorf("said %q, want the queued Track announced when it starts", said)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if d := s.Description(); d != "" {
			t.Errorf("description after the Queue ran out = %q, want it cleared", d)
		}
		if a, b := l.playCount(t, 0), l.playCount(t, 1); a != 1 || b != 1 {
			t.Errorf("play counts = %d, %d; want 1 each", a, b)
		}

		if err := m.Play(l.in.ID, l.tracks[0]); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if n := l.playCount(t, 0); n != 2 {
			t.Errorf("play count after playing again = %d, want 2", n)
		}
	})
}

func TestNowPlayingStaysQuietWhenItsSettingsAreOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{})
		m, p := newManagerWithLibrary(t, l)
		m.Connect(l.in.ID, cfg)
		synctest.Wait()

		if err := m.Play(l.in.ID, l.tracks[0]); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		s := p.Live()[0]
		if said, d := s.Said(), s.Description(); len(said) != 0 || d != "" {
			t.Errorf("said %q, description %q; want neither", said, d)
		}
		if n := l.playCount(t, 0); n != 1 {
			t.Errorf("play count = %d, want 1 whatever the settings", n)
		}
	})
}

// A Voice platform with a rate limit can take most of the time an
// announcement has. That mustn't cost the latest one.
func TestTheLastOfQuickChangesIsAnnouncedHoweverSlowTheChatIs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInChat: true})
		p := &voicetest.Platform{Channels: channels, ChatDelay: 8 * time.Second}
		m := instance.NewManager(instance.Options{
			Platforms:  voice.Platforms{voice.TeamSpeak3: p},
			Backoff:    backoff,
			Store:      l.db,
			NewEncoder: audiotest.NewEncoderFunc(),
			Decode:     func(string, time.Duration) (io.ReadCloser, error) { return audiotest.Tone(minute, 100), nil },
		})
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		m.Connect(l.in.ID, cfg)
		synctest.Wait()
		last := l.tracks[1]
		last.Title = "Last"
		for _, tr := range []instance.Track{l.tracks[0], l.tracks[1], last} {
			if err := m.Play(l.in.ID, tr); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if said := p.Live()[0].Said(); len(said) != 2 || said[1] != "Now playing: Last" {
			t.Errorf("said %q, want the first and the last Track", said)
		}
	})
}

// The new connection may show nothing of what the old one did.
func TestTheDescriptionIsSetAgainAfterAReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInChat: true, NowPlayingInDescription: true})
		m, p := newManagerWithLibrary(t, l)
		m.Connect(l.in.ID, cfg)
		synctest.Wait()
		if err := m.Play(l.in.ID, l.tracks[0]); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if err := m.Pause(l.in.ID); err != nil {
			t.Fatal(err)
		}
		p.Live()[0].Drop(errors.New("connection timed out"))
		time.Sleep(time.Minute)
		synctest.Wait()
		s := p.Live()[0]
		if d := s.Description(); d != "⏸ New Order – Blue Monday" {
			t.Errorf("description after the reconnect = %q, want the paused Track", d)
		}
		if said := s.Said(); len(said) != 0 {
			t.Errorf("said %q after the reconnect, want no Track announced twice", said)
		}
		if n := l.playCount(t, 0); n != 1 {
			t.Errorf("play count = %d, want 1", n)
		}
	})
}
