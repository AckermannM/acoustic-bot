package instance_test

import (
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// attemptSpacing is the least time between two attempts to connect to one
// TeamSpeak server host.
const attemptSpacing = 5 * time.Second

var channels = []voice.Channel{
	{ID: "1", Name: "[*spacer]---", Path: "[*spacer]---"},
	{ID: "2", Name: "Music", Path: "Music"},
	{ID: "3", ParentID: "2", Name: "Lounge", Path: "Music/Lounge"},
}

var cfg = voice.Config{
	Platform: voice.TeamSpeak3,
	Identity: "secret-1",
	Address:  "ts.example.org",
	Nickname: "DJ Bot",
	Channel:  "Music",
}

// backoff has no jitter, so tests can tell when each attempt is due.
var backoff = instance.Backoff{Initial: 2 * time.Second, Max: 10 * time.Second, Factor: 2}

// errClones is how an adapter reports TeamSpeak's error 521: the server
// hasn't reaped the Instance's last session yet.
var errClones = errors.New("too many clones already connected (521)")

func newManager(t *testing.T) (*instance.Manager, *voicetest.Platform) {
	t.Helper()
	p := &voicetest.Platform{Channels: channels}
	m := instance.NewManager(instance.Options{Platforms: voice.Platforms{voice.TeamSpeak3: p}, Backoff: backoff})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p
}

func TestAnInstanceConnectsToItsChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)

		m.Connect(7, cfg)
		synctest.Wait()

		st := m.Status(7)
		if st.State != instance.Connected || st.Channel == nil || st.Channel.Path != "Music" {
			t.Fatalf("status = %+v, want connected in Music", st)
		}
		live := p.Live()
		if len(live) != 1 || live[0].Config() != cfg {
			t.Fatalf("live sessions = %v, want one connected with %+v", live, cfg)
		}
	})
}

func TestDisconnectLeavesTheVoiceServerCleanly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		m.Connect(7, cfg)
		synctest.Wait()

		if err := m.Disconnect(t.Context(), 7); err != nil {
			t.Fatal(err)
		}

		if st := m.Status(7); st.State != instance.Disconnected || st.Channel != nil {
			t.Errorf("status = %+v, want disconnected", st)
		}
		s := p.Sessions()
		if len(s) != 1 || !s[0].Disconnected() {
			t.Errorf("sessions = %v, want the one session disconnected cleanly", s)
		}
	})
}

// refuseFirst makes the first n attempts fail with err.
func refuseFirst(p *voicetest.Platform, n int, err error) {
	tries := 0
	p.Refuse = func(voice.Config) error {
		tries++
		if tries <= n {
			return err
		}
		return nil
	}
}

// gaps returns the time between consecutive attempts.
func gaps(p *voicetest.Platform) []time.Duration {
	a := p.Attempts()
	var out []time.Duration
	for i := 1; i < len(a); i++ {
		out = append(out, a[i].At.Sub(a[i-1].At))
	}
	return out
}

func TestConnectingRetriesTooManyClonesWithBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		refuseFirst(p, 4, errClones)

		m.Connect(7, cfg)
		synctest.Wait()
		if st := m.Status(7); st.State != instance.Reconnecting || st.Error == "" {
			t.Errorf("status after a refusal = %+v, want reconnecting with the error", st)
		}

		time.Sleep(time.Minute)
		synctest.Wait()

		// Backoff 2s, 4s, 8s, 10s, but never sooner than attemptSpacing.
		want := "[5s 5s 8s 10s]"
		if got := fmt.Sprint(gaps(p)); got != want {
			t.Errorf("gaps between attempts = %s, want %s", got, want)
		}
		if st := m.Status(7); st.State != instance.Connected || st.Error != "" {
			t.Errorf("status = %+v, want connected", st)
		}
	})
}

func TestADroppedConnectionComesBackAfterAPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		refuseFirst(p, 2, errClones) // earlier failures don't lengthen the pause
		m.Connect(7, cfg)
		time.Sleep(time.Minute)
		synctest.Wait()

		p.Sessions()[0].Drop(errors.New("connection timed out"))
		synctest.Wait()
		if st := m.Status(7); st.State != instance.Reconnecting || st.Channel != nil {
			t.Errorf("status after the drop = %+v, want reconnecting", st)
		}

		time.Sleep(2 * time.Second)
		synctest.Wait()

		if st := m.Status(7); st.State != instance.Connected {
			t.Errorf("status = %+v, want connected again", st)
		}
		if n := len(p.Attempts()); n != 4 {
			t.Errorf("attempts = %d, want 4", n)
		}
	})
}

func TestPermanentFailuresAreNeverRetried(t *testing.T) {
	cases := []struct {
		name string
		err  error
		// dropped means the failure ends a live session; otherwise it
		// refuses the first attempt.
		dropped bool
	}{
		{"banned when connecting", fmt.Errorf("connection failed (3329): %w", voice.ErrBanned), false},
		{"wrong server password", fmt.Errorf("invalid server password (1028): %w", voice.ErrRefused), false},
		{"banned while connected", fmt.Errorf("removed: %w", voice.ErrBanned), true},
		{"kicked from the server, not to return", fmt.Errorf("removed: %w", voice.ErrKicked), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := &voicetest.Platform{Channels: channels}
				var gaveUp []int64
				m := instance.NewManager(instance.Options{
					Platforms: voice.Platforms{voice.TeamSpeak3: p},
					Backoff:   backoff,
					OnGiveUp:  func(id int64, err error) { gaveUp = append(gaveUp, id) },
				})
				defer m.Shutdown(t.Context())
				if !c.dropped {
					refuseFirst(p, 1, c.err)
				}

				m.Connect(7, cfg)
				synctest.Wait()
				if c.dropped {
					p.Sessions()[0].Drop(c.err)
				}
				time.Sleep(time.Hour)
				synctest.Wait()

				if n := len(p.Attempts()); n != 1 {
					t.Errorf("attempts = %d, want 1", n)
				}
				if st := m.Status(7); st.State != instance.Disconnected || st.Error != c.err.Error() {
					t.Errorf("status = %+v, want disconnected with %q", st, c.err)
				}
				if fmt.Sprint(gaveUp) != "[7]" {
					t.Errorf("OnGiveUp called for %v, want [7]", gaveUp)
				}

				// Connecting again is up to a User.
				p.Refuse = nil
				m.Connect(7, cfg)
				synctest.Wait()
				if st := m.Status(7); st.State != instance.Connected || st.Error != "" {
					t.Errorf("status after connecting again = %+v, want connected", st)
				}
			})
		})
	}
}

func TestAMovedInstanceComesBackToItsNewChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		m.Connect(7, cfg)
		synctest.Wait()

		chs, err := m.Channels(7)
		if err != nil || len(chs) != len(channels) {
			t.Fatalf("Channels = %v, %v; want the server's channels", chs, err)
		}
		if err := m.Move(t.Context(), 7, "3", ""); err != nil {
			t.Fatal(err)
		}
		if st := m.Status(7); st.Channel == nil || st.Channel.Path != "Music/Lounge" {
			t.Fatalf("status after the move = %+v, want in Music/Lounge", st)
		}

		p.Sessions()[0].Drop(errors.New("connection timed out"))
		time.Sleep(time.Minute)
		synctest.Wait()
		if a := p.Attempts(); a[len(a)-1].Config.ChannelID != "3" {
			t.Errorf("reconnected with %+v, want channel ID 3", a[len(a)-1].Config)
		}

		if st := m.Status(7); st.State != instance.Connected || st.Channel.Path != "Music/Lounge" {
			t.Errorf("status after reconnecting = %+v, want back in Music/Lounge", st)
		}
	})
}

func TestAnInstanceThatIsNotConnectedCantMove(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		if err := m.Move(t.Context(), 7, "3", ""); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("Move before Connect: err = %v, want ErrNotConnected", err)
		}
		if _, err := m.Channels(7); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("Channels before Connect: err = %v, want ErrNotConnected", err)
		}

		refuseFirst(p, 1, errClones)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Move(t.Context(), 7, "3", ""); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("Move while reconnecting: err = %v, want ErrNotConnected", err)
		}
	})
}

func TestShutdownDisconnectsEveryInstanceCleanly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &voicetest.Platform{Channels: channels}
		m := instance.NewManager(instance.Options{Platforms: voice.Platforms{voice.TeamSpeak3: p}, Backoff: backoff})
		for id := range int64(3) {
			m.Connect(id, cfg)
		}
		time.Sleep(3 * attemptSpacing)
		synctest.Wait()
		// A fourth waits out its backoff.
		p.Refuse = func(voice.Config) error { return errClones }
		m.Connect(3, cfg)
		synctest.Wait()

		m.Shutdown(t.Context())
		time.Sleep(time.Hour)
		synctest.Wait()

		sessions := p.Sessions()
		if len(sessions) != 3 {
			t.Fatalf("sessions = %d, want 3", len(sessions))
		}
		for i, s := range sessions {
			if !s.Disconnected() {
				t.Errorf("session %d didn't disconnect cleanly", i)
			}
		}
		if n := len(p.Attempts()); n != 4 {
			t.Errorf("attempts = %d, want 4: nothing connects after Shutdown", n)
		}
		for id := range int64(4) {
			if st := m.Status(id); st.State != instance.Disconnected {
				t.Errorf("Instance %d: status = %+v, want disconnected", id, st)
			}
		}
	})
}

func TestAnAttemptThatHangsIsGivenUpAfterAWhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		p.Unreachable.Store(true)

		m.Connect(7, cfg)
		time.Sleep(instance.AttemptTimeout + time.Second)
		synctest.Wait()

		if st := m.Status(7); st.State != instance.Reconnecting || st.Error == "" {
			t.Errorf("status = %+v, want reconnecting with an error", st)
		}
		p.Unreachable.Store(false)
		time.Sleep(time.Minute)
		synctest.Wait()
		if st := m.Status(7); st.State != instance.Connected {
			t.Errorf("status = %+v, want connected once the server answers", st)
		}
	})
}

func TestEditedSettingsReachTheNextReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		m.Connect(7, cfg)
		synctest.Wait()

		edited := cfg
		edited.Nickname, edited.Address = "Renamed Bot", "ts2.example.org"
		m.Reconfigure(7, edited)
		p.Sessions()[0].Drop(errors.New("connection timed out"))
		time.Sleep(time.Minute)
		synctest.Wait()

		a := p.Attempts()
		if len(a) != 2 || a[1].Config != edited {
			t.Errorf("attempts = %+v, want the reconnect with %+v", a, edited)
		}
		m.Reconfigure(8, edited) // not running: nothing to do
		if st := m.Status(8); st.State != instance.Disconnected {
			t.Errorf("Reconfigure started Instance 8: %+v", st)
		}
	})
}

// TeamSpeak bans an IP that connects several times in quick succession, so
// attempts to one Voice server are spaced out across the whole Host.
func TestAttemptsToOneVoiceServerAreSpacedOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		other := cfg
		other.Address = "elsewhere.example.org"
		sameWithPort := cfg
		sameWithPort.Address = "TS.example.org:9987"

		m.Connect(1, cfg)
		m.Connect(2, sameWithPort)
		m.Connect(3, other)
		synctest.Wait()
		if n := len(p.Attempts()); n != 2 {
			t.Fatalf("attempts at once = %d, want 2: one per Voice server", n)
		}

		time.Sleep(attemptSpacing)
		synctest.Wait()
		if n := len(p.Attempts()); n != 3 {
			t.Fatalf("attempts after %s = %d, want 3", attemptSpacing, n)
		}

		// Spamming disconnect and connect doesn't hurry it either.
		for range 4 {
			if err := m.Disconnect(t.Context(), 1); err != nil {
				t.Fatal(err)
			}
			m.Connect(1, cfg)
			time.Sleep(time.Second)
			synctest.Wait()
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		var last time.Time
		for _, a := range p.Attempts() {
			if a.Config.Address == other.Address {
				continue
			}
			if !last.IsZero() && a.At.Sub(last) < attemptSpacing {
				t.Errorf("attempts %s apart, want at least %s", a.At.Sub(last), attemptSpacing)
			}
			last = a.At
		}
		if st := m.Status(1); st.State != instance.Connected {
			t.Errorf("status = %+v, want connected", st)
		}
	})
}

func TestAnInstanceCanBeGivenItsChannelByID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _ := newManager(t)
		byID := cfg
		byID.Channel, byID.ChannelID = "", "3"

		m.Connect(7, byID)
		synctest.Wait()

		if st := m.Status(7); st.Channel == nil || st.Channel.Path != "Music/Lounge" {
			t.Fatalf("status = %+v, want in Music/Lounge", st)
		}
	})
}
