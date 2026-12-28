package fluxer_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	fluxergo "github.com/invaliduser231/fluxer-go"
)

// staysConnected fails the test if the Session ends within the time it takes
// to judge why the bot is out of voice.
func staysConnected(t *testing.T, s voice.Session) {
	t.Helper()
	select {
	case <-s.Done():
		t.Fatalf("the Session ended: %v", s.Err())
	case <-time.After(1500 * time.Millisecond):
	}
}

// inCommunity is a channel as an event of the community 1 carries it.
func inCommunity(ch fluxergo.Channel) fluxergo.Channel {
	ch.GuildID = "1"
	return ch
}

// The gateway reports a moderator's disconnect and a lost voice connection
// the same way; the state of the room tells them apart (ADR 0006).
func TestOnlyAModeratorsDisconnectIsAKick(t *testing.T) {
	loud := inCommunity(fluxerfake.VoiceChannel("11", "Loud", "20", 5))
	for name, c := range map[string]struct {
		out  func(*fluxerfake.Server)
		kick bool
	}{
		"disconnected, with a healthy room": {(*fluxerfake.Server).Kick, true},
		"disconnected, and LiveKit says so afterwards": {func(s *fluxerfake.Server) {
			s.Kick()
			s.Rooms()[0].Lose(fluxerfake.Removed)
		}, true},
		"disconnected, and LiveKit says so first": {func(s *fluxerfake.Server) {
			s.Rooms()[0].Lose(fluxerfake.Removed)
			s.Kick()
		}, true},
		"the room was reconnecting": {func(s *fluxerfake.Server) {
			s.Rooms()[0].Falter()
			s.Kick()
		}, false},
		"the room starts reconnecting right after": {func(s *fluxerfake.Server) {
			s.Kick()
			s.Rooms()[0].Falter()
		}, false},
		"the room failed": {func(s *fluxerfake.Server) {
			s.Kick()
			s.Rooms()[0].Lose("connection to room failed")
		}, false},
		"only the room is gone": {func(s *fluxerfake.Server) { s.Rooms()[0].Lose(fluxerfake.Removed) }, false},
		"the channel was deleted": {func(s *fluxerfake.Server) {
			s.Kick()
			s.API.Dispatch("CHANNEL_DELETE", loud)
		}, false},
		"the bot may no longer join the channel": {func(s *fluxerfake.Server) {
			s.API.Dispatch("CHANNEL_UPDATE", fluxerfake.Deny(loud, fluxergo.PermConnect))
			s.Kick()
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newServer(t)
			session := connect(t, s)
			c.out(s)
			err := waitEnded(t, session)
			if err == nil {
				t.Fatal("the Session ended without a cause")
			}
			if errors.Is(err, voice.ErrKicked) != c.kick || voice.Permanent(err) != c.kick {
				t.Errorf("Err = %v, want a kick: %v", err, c.kick)
			}
			if got := s.Occupied(); len(got) != 0 {
				t.Errorf("a ghost is left in %v", got)
			}
		})
	}
}

// The gateway may report the lost voice connection only once the room has
// repaired itself, however long that took.
func TestAnOutageIsNoKickHoweverLongItLasted(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		outage, calm time.Duration
		kick         bool
	}{
		"right after a long outage":         {6 * time.Second, 0, false},
		"long after an outage was repaired": {time.Second, 6 * time.Second, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newServer(t)
			session := connect(t, s)
			s.Rooms()[0].Falter()
			time.Sleep(c.outage)
			s.Rooms()[0].Recover()
			time.Sleep(c.calm)
			s.Kick()
			if err := waitEnded(t, session); err == nil || errors.Is(err, voice.ErrKicked) != c.kick {
				t.Errorf("Err = %v, want a kick: %v", err, c.kick)
			}
		})
	}
}

// A moderator may drag the bot into a channel it couldn't join by itself.
func TestADisconnectFromAChannelTheBotWasDraggedIntoIsAKick(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	session := connect(t, s)
	s.API.Dispatch("CHANNEL_UPDATE", fluxerfake.Deny(inCommunity(fluxerfake.VoiceChannel("12", "Quiet", "20", 6)), fluxergo.PermConnect))
	s.Drag("12")
	eventually(t, "the Session is in 12", func() bool { return session.Channel().ID == "12" })
	s.Kick()
	if err := waitEnded(t, session); !errors.Is(err, voice.ErrKicked) {
		t.Errorf("Err = %v, want a kick", err)
	}
}

func TestASessionStaysThroughMovesByOthersAndRegionChanges(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	session := connect(t, s)
	s.Drag("12")
	eventually(t, "a room for 12", func() bool { return len(s.Rooms()) == 2 })
	// The server ends the old room, too.
	s.Rooms()[0].Lose(fluxerfake.Removed)
	eventually(t, "the Session is in 12", func() bool { return session.Channel().ID == "12" })
	s.ChangeRegion()
	eventually(t, "a new room for 12", func() bool { return len(s.Rooms()) == 3 && s.Rooms()[1].Left() })
	staysConnected(t, session)
	if r := s.Rooms()[2]; r.Channel != "12" || r.Left() {
		t.Errorf("last room: channel %s, left: %v; want 12, still in it", r.Channel, r.Left())
	}
	// The new room is the one that counts now.
	s.Rooms()[2].Lose("connection to room failed")
	if err := waitEnded(t, session); err == nil || voice.Permanent(err) {
		t.Errorf("Err = %v, want one worth another attempt", err)
	}
}

// A new region ends the old room just before the bot is told of the new one.
func TestARoomThatEndsForItsSuccessorIsNoLoss(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	session := connect(t, s)
	s.Rooms()[0].Lose("room closed")
	s.ChangeRegion()
	staysConnected(t, session)
	if n := len(s.Rooms()); n != 2 {
		t.Errorf("%d rooms, want 2", n)
	}
}

// fluxer-go's voice module keeps such a failure to itself.
func TestAFailureToFollowAForcedMoveEndsTheSession(t *testing.T) {
	t.Parallel()
	for name, move := range map[string]func(*fluxerfake.Server){
		"a drag":       func(s *fluxerfake.Server) { s.Drag("12") },
		"a new region": (*fluxerfake.Server).ChangeRegion,
	} {
		s := newServer(t)
		session := connect(t, s)
		s.RefuseRoom(errors.New("no room"))
		move(s)
		if err := waitEnded(t, session); err == nil || voice.Permanent(err) {
			t.Errorf("%s: Err = %v, want one worth another attempt", name, err)
		}
	}
}

func TestADroppedGatewayConnectionIsRepaired(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	session := connect(t, s)
	s.API.Drop()
	eventually(t, "the gateway connection is back", func() bool { return s.API.Stats().Resumes == 1 && s.API.Connections() == 1 })
	eventually(t, "the Session moves again", func() bool { return session.Move(t.Context(), "12", "") == nil })
	if got := s.Occupied(); !slices.Equal(got, []string{"12"}) {
		t.Errorf("the bot is shown in %v, want 12", got)
	}
}

// After a restart the installation knows nothing of the gateway session, to
// which the voice connection belongs.
func TestARestartedInstallationIsWorthAnotherAttempt(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	session := connect(t, s)
	s.API.InvalidateSessions()
	if err := waitEnded(t, session); err == nil || voice.Permanent(err) {
		t.Errorf("Err = %v, want one worth another attempt", err)
	}
	connect(t, s)
	if got := s.Occupied(); !slices.Equal(got, []string{"11"}) {
		t.Errorf("the bot is shown in %v, want 11", got)
	}

	// While it is still starting, whatever stands in front of it answers.
	for _, status := range []int{502, 503, 404, 403} {
		s.API.FailOnce("GET /v1/guilds/{guild}", status, "<html>starting</html>")
		again, err := s.Platform().Connect(t.Context(), config(s))
		if err == nil {
			_ = again.Disconnect(t.Context())
		}
		if voice.Permanent(err) {
			t.Errorf("with status %d from a proxy: err = %v, want one worth another attempt", status, err)
		}
	}
}

func TestABotTakenOutOfTheCommunityStaysAway(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	session := connect(t, s)
	s.API.Dispatch("GUILD_DELETE", fluxergo.GuildDelete{ID: "1", Unavailable: true})
	s.API.Dispatch("GUILD_DELETE", fluxergo.GuildDelete{ID: "2"})
	staysConnected(t, session)
	s.API.Dispatch("GUILD_DELETE", fluxergo.GuildDelete{ID: "1"})
	if err := waitEnded(t, session); !voice.Permanent(err) || !strings.Contains(err.Error(), "community") {
		t.Errorf("Err = %v, want a permanent one about the community", err)
	}
}

func TestARefusedJoinSaysWhyAndWhetherToTryAgain(t *testing.T) {
	for code, want := range map[string]struct {
		permanent bool
		reason    string
	}{
		"VOICE_PERMISSION_DENIED":        {true, "isn't allowed to join"},
		"VOICE_CHANNEL_FULL":             {false, "channel is full"},
		"VOICE_MEMBER_TIMED_OUT":         {false, "timed out"},
		"VOICE_CONNECTION_LIMIT_REACHED": {false, "too many voice connections"},
		"VOICE_E2EE_REQUIRED":            {true, "new voice server"},
		"VOICE_P2P_CONSENT_REQUIRED":     {true, "peer-to-peer"},
		"VOICE_P2P_UNAVAILABLE":          {true, "peer-to-peer"},
		"VOICE_NOT_CONFIGURED":           {true, "no voice server"},
		"VOICE_ENGINE_UNAVAILABLE":       {false, "isn't available"},
		"VOICE_CHANNEL_NOT_FOUND":        {true, "no such voice channel"},
		"VOICE_SOMETHING_NEW":            {false, "VOICE_SOMETHING_NEW"},
	} {
		t.Run(code, func(t *testing.T) {
			t.Parallel()
			s := newServer(t)
			s.RefuseVoice(code)
			_, err := s.Platform().Connect(t.Context(), config(s))
			if err == nil || voice.Permanent(err) != want.permanent || !strings.Contains(err.Error(), want.reason) {
				t.Errorf("err = %v, want %q, permanent: %v", err, want.reason, want.permanent)
			}
		})
	}
}

// barredServer is newServer's community with more channels: one that is
// peer-to-peer (13), one the bot may not join (14) and one where it may not
// speak (15).
func barredServer(t *testing.T) *fluxerfake.Server {
	s := fluxerfake.New(t)
	s.AddCommunity("1", "Friends",
		fluxerfake.VoiceChannel("11", "Loud", "", 1),
		fluxerfake.PeerToPeer(fluxerfake.VoiceChannel("13", "Direct", "", 2)),
		fluxerfake.Deny(inCommunity(fluxerfake.VoiceChannel("14", "Private", "", 3)), fluxergo.PermConnect),
		fluxerfake.Deny(inCommunity(fluxerfake.VoiceChannel("15", "Talk", "", 4)), fluxergo.PermSpeak),
	)
	return s
}

// checkBarred checks what barredServer's channels say about themselves.
func checkBarred(t *testing.T, chs []voice.Channel) {
	t.Helper()
	want := map[string]struct{ unavailable, silenced string }{
		"11": {}, "13": {unavailable: "peer-to-peer"}, "14": {unavailable: "isn't allowed to join"}, "15": {silenced: "isn't allowed to speak"},
	}
	if len(chs) != len(want) {
		t.Fatalf("%d channels, want %d", len(chs), len(want))
	}
	for _, ch := range chs {
		w := want[ch.ID]
		if (ch.Unavailable == "") != (w.unavailable == "") || !strings.Contains(ch.Unavailable, w.unavailable) {
			t.Errorf("channel %s: unavailable = %q, want %q", ch.Name, ch.Unavailable, w.unavailable)
		}
		if (ch.Silenced == "") != (w.silenced == "") || !strings.Contains(ch.Silenced, w.silenced) {
			t.Errorf("channel %s: silenced = %q, want %q", ch.Name, ch.Silenced, w.silenced)
		}
	}
}

func TestChannelsSayWhatABotCantDoThere(t *testing.T) {
	s := barredServer(t)
	account, err := s.Platform().CheckAccount(t.Context(), s.Address, fluxerfake.Token)
	if err != nil {
		t.Fatal(err)
	}
	checkBarred(t, account.Communities[0].Channels)

	session := connect(t, s)
	checkBarred(t, session.Channels())
	for _, to := range []string{"13", "14"} {
		if err := session.Move(t.Context(), to, ""); !voice.Permanent(err) {
			t.Errorf("move to %s: err = %v, want a permanent one", to, err)
		}
		cfg := config(s)
		cfg.ChannelID = to
		if _, err := s.Platform().Connect(t.Context(), cfg); !voice.Permanent(err) {
			t.Errorf("connect to %s: err = %v, want a permanent one", to, err)
		}
	}
	if got := session.Channel().ID; got != "11" {
		t.Errorf("channel = %s, want 11", got)
	}
}

func TestAMuteBotSaysSo(t *testing.T) {
	s := barredServer(t)
	session := connect(t, s)
	quiet := func() bool { return session.Channel().Silenced != "" }
	if quiet() {
		t.Fatalf("silenced = %q in a channel where it may speak", session.Channel().Silenced)
	}
	if err := session.Move(t.Context(), "15", ""); err != nil {
		t.Fatal(err)
	}
	if !quiet() {
		t.Error("nothing says the bot may not speak")
	}
	if err := session.Move(t.Context(), "11", ""); err != nil {
		t.Fatal(err)
	}

	// Each change is announced, so that what shows it follows.
	drain := func() {
		select {
		case <-session.Changes():
		default:
		}
	}
	drain()
	s.Mute(true)
	eventually(t, "a moderator's mute shows", quiet)
	<-session.Changes()
	s.Mute(false)
	eventually(t, "the mute is over", func() bool { return !quiet() })
	<-session.Changes()

	s.API.Dispatch("GUILD_ROLE_UPDATE", fluxergo.GuildRoleUpdate{GuildID: "1", Role: fluxergo.Role{
		ID: "1", Name: "@everyone", Permissions: fluxergo.PermViewChannel | fluxergo.PermConnect,
	}})
	eventually(t, "the lost permission shows", quiet)
	<-session.Changes()
	// A role of the bot's own gives it back.
	s.API.Dispatch("GUILD_ROLE_CREATE", fluxergo.GuildRoleCreate{GuildID: "1", Role: fluxergo.Role{ID: "7", Name: "DJ", Permissions: fluxergo.PermSpeak}})
	s.API.Dispatch("GUILD_MEMBER_UPDATE", fluxergo.Member{GuildID: "1", User: &fluxergo.User{ID: "42"}, Roles: []string{}})
	s.API.Dispatch("GUILD_MEMBER_UPDATE", fluxergo.Member{GuildID: "1", User: &fluxergo.User{ID: fluxerfake.BotID}, Roles: []string{"7"}})
	eventually(t, "the permission is back", func() bool { return !quiet() })
}
