package fluxer_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	fluxergo "github.com/invaliduser231/fluxer-go"
)

// newServer is a Fluxer installation whose bot account is in the community
// "Friends" (ID 1), with the voice channels Lobby (10), Music/Loud (11) and
// Music/Quiet (12).
func newServer(t *testing.T) *fluxerfake.Server {
	t.Helper()
	s := fluxerfake.New(t)
	s.AddCommunity("1", "Friends",
		fluxerfake.VoiceChannel("12", "Quiet", "20", 6),
		fluxerfake.VoiceChannel("11", "Loud", "20", 5),
		fluxerfake.Category("20", "Music", 4),
		fluxergo.Channel{ID: "30", Type: fluxergo.ChannelText, Name: "general", Position: 1},
		fluxerfake.VoiceChannel("10", "Lobby", "", 7),
	)
	return s
}

func config(s *fluxerfake.Server) voice.Config {
	return voice.Config{Platform: voice.Fluxer, Identity: fluxerfake.Token, Address: s.Address, Community: "1", ChannelID: "11"}
}

func connect(t *testing.T, s *fluxerfake.Server) voice.Session {
	t.Helper()
	session, err := s.Platform().Connect(t.Context(), config(s))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Disconnect(context.Background()) })
	return session
}

// eventually waits until ok.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
	}
}

func waitEnded(t *testing.T, s voice.Session) error {
	t.Helper()
	select {
	case <-s.Done():
		return s.Err()
	case <-time.After(5 * time.Second):
		t.Fatal("the Session didn't end")
		return nil
	}
}

func TestASessionSitsInItsChannelUntilItDisconnects(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	if got, want := session.Channel(), (voice.Channel{ID: "11", Name: "Loud", Path: "Music/Loud", Bitrate: 64_000}); got != want {
		t.Errorf("channel = %+v, want %+v", got, want)
	}
	if got := s.Occupied(); !slices.Equal(got, []string{"11"}) {
		t.Errorf("the bot is shown in %v, want 11", got)
	}
	// In Fluxer's order: no category first, then category by category.
	var paths []string
	for _, ch := range session.Channels() {
		paths = append(paths, ch.Path)
	}
	if want := []string{"Lobby", "Music/Loud", "Music/Quiet"}; !slices.Equal(paths, want) {
		t.Errorf("channels = %v, want %v", paths, want)
	}

	if err := session.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.Occupied(); len(got) != 0 {
		t.Errorf("a ghost is left in %v", got)
	}
	if err := waitEnded(t, session); err != nil {
		t.Errorf("Err after Disconnect = %v, want nil", err)
	}
	eventually(t, "the gateway connection closed", func() bool { return s.API.Connections() == 0 })
	if _, open := <-session.Messages(); open {
		t.Error("Messages is still open")
	}
	if err := session.Move(t.Context(), "12", ""); err == nil {
		t.Error("a Session that ended still moves")
	}
}

func TestASessionMovesWithoutLeavingAGhost(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	for _, to := range []string{"12", "10", "11"} {
		if err := session.Move(t.Context(), to, ""); err != nil {
			t.Fatalf("move to %s: %v", to, err)
		}
		if got := session.Channel().ID; got != to {
			t.Errorf("channel = %s, want %s", got, to)
		}
		if got := s.Occupied(); !slices.Equal(got, []string{to}) {
			t.Errorf("the bot is shown in %v, want %s", got, to)
		}
	}
	rooms := s.Rooms()
	for _, r := range rooms[:len(rooms)-1] {
		if !r.Left() {
			t.Errorf("the room of channel %s wasn't left", r.Channel)
		}
	}
	if err := session.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.Occupied(); len(got) != 0 {
		t.Errorf("a ghost is left in %v", got)
	}
	if !rooms[len(rooms)-1].Left() {
		t.Error("the last room wasn't left")
	}
}

func TestARefusedMoveLeavesTheSessionWhereItIs(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	s.RefuseVoice("VOICE_CHANNEL_FULL")
	if err := session.Move(t.Context(), "12", ""); err == nil {
		t.Fatal("the refused move succeeded")
	}
	if err := session.Move(t.Context(), "99", ""); err == nil {
		t.Fatal("moved to a channel that doesn't exist")
	}
	if err := session.Move(t.Context(), "30", ""); err == nil {
		t.Fatal("moved to a text channel")
	}
	if got := session.Channel().ID; got != "11" {
		t.Errorf("channel = %s, want 11", got)
	}
	// It still moves, and a later disconnect by someone else isn't taken for
	// part of a move.
	if err := session.Move(t.Context(), "12", ""); err != nil {
		t.Fatal(err)
	}
	s.Kick()
	if err := waitEnded(t, session); err == nil {
		t.Error("the Session ended without a cause")
	}
}

func TestAMoveThatFailsHalfwayEndsTheSession(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	s.RefuseRoom(errors.New("no room"))
	if err := session.Move(t.Context(), "12", ""); err == nil {
		t.Fatal("the move succeeded")
	}
	// Fluxer has taken it out of its old channel: the Instance reconnects.
	if err := waitEnded(t, session); err == nil || voice.Permanent(err) {
		t.Errorf("Err = %v, want one worth another attempt", err)
	}
	if got := s.Occupied(); len(got) != 0 {
		t.Errorf("a ghost is left in %v", got)
	}
}

func TestASessionThatLosesVoiceEndsWithACause(t *testing.T) {
	for name, lose := range map[string]func(*fluxerfake.Server){
		"the room breaks":     func(s *fluxerfake.Server) { s.Rooms()[0].Lose("connection lost") },
		"it is taken out":     (*fluxerfake.Server).Kick,
		"the token was reset": func(s *fluxerfake.Server) { s.API.SetToken("1000.other"); s.API.InvalidateSessions() },
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			session := connect(t, s)
			lose(s)
			if err := waitEnded(t, session); err == nil {
				t.Error("the Session ended without a cause")
			} else if permanent := name == "the token was reset"; voice.Permanent(err) != permanent {
				t.Errorf("Err = %v, permanent: %v, want %v", err, !permanent, permanent)
			}
		})
	}
}

func TestASessionFollowsTheBotWhenSomeoneMovesIt(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	s.Drag("12")
	eventually(t, "the Session is in 12", func() bool { return session.Channel().ID == "12" })
	if err := session.Move(t.Context(), "10", ""); err != nil {
		t.Fatal(err)
	}
	if got := s.Occupied(); !slices.Equal(got, []string{"10"}) {
		t.Errorf("the bot is shown in %v, want 10", got)
	}
}

func TestTheChannelListFollowsTheCommunity(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	renamed := fluxerfake.VoiceChannel("11", "Louder", "20", 5)
	renamed.GuildID = "1"
	s.API.Dispatch("CHANNEL_UPDATE", renamed)
	eventually(t, "the channel is renamed", func() bool { return session.Channel().Path == "Music/Louder" })
	gone := fluxerfake.VoiceChannel("12", "Quiet", "20", 6)
	gone.GuildID = "1"
	s.API.Dispatch("CHANNEL_DELETE", gone)
	eventually(t, "the deleted channel is gone", func() bool { return len(session.Channels()) == 2 })
	elsewhere := fluxerfake.VoiceChannel("13", "Elsewhere", "", 1)
	elsewhere.GuildID = "2"
	s.API.Dispatch("CHANNEL_CREATE", elsewhere)
	added := fluxerfake.VoiceChannel("14", "New", "", 9)
	added.GuildID = "1"
	s.API.Dispatch("CHANNEL_CREATE", added)
	eventually(t, "the new channel is listed", func() bool { return len(session.Channels()) == 3 })
}

func TestAConnectThatCantSucceedSaysSoForGood(t *testing.T) {
	s := newServer(t)
	for name, edit := range map[string]func(*voice.Config){
		"a wrong token":              func(c *voice.Config) { c.Identity = "1000.wrong" },
		"a community it isn't in":    func(c *voice.Config) { c.Community = "2" },
		"no such channel":            func(c *voice.Config) { c.ChannelID = "99" },
		"a text channel":             func(c *voice.Config) { c.ChannelID = "30" },
		"no channel":                 func(c *voice.Config) { c.ChannelID = "" },
		"an address with a path":     func(c *voice.Config) { c.Address = s.Address + "/channels/1" },
		"an address of a wrong type": func(c *voice.Config) { c.Address = "ftp://fluxer.example.org" },
	} {
		cfg := config(s)
		edit(&cfg)
		_, err := s.Platform().Connect(t.Context(), cfg)
		if !voice.Permanent(err) {
			t.Errorf("%s: err = %v, want a permanent one", name, err)
		}
	}
	eventually(t, "every gateway connection closed", func() bool { return s.API.Connections() == 0 })
}

func TestAConnectThatFailsForNowIsWorthAnotherAttempt(t *testing.T) {
	s := newServer(t)
	s.RefuseRoom(errors.New("no room"))
	if _, err := s.Platform().Connect(t.Context(), config(s)); err == nil || voice.Permanent(err) {
		t.Errorf("without a room: err = %v, want one worth another attempt", err)
	}
	if got := s.Occupied(); len(got) != 0 {
		t.Errorf("a ghost is left in %v", got)
	}
	cfg := config(s)
	cfg.Address = "http://127.0.0.1:1"
	if _, err := s.Platform().Connect(t.Context(), cfg); err == nil || voice.Permanent(err) {
		t.Errorf("unreachable: err = %v, want one worth another attempt", err)
	}
	connect(t, s)
}

// Voice identities are still known by their UID alone, so a Fluxer user must
// not be shown with one: it could be linked to a User on another platform.
func TestNobodyOnFluxerPassesForALinkedUser(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	s.API.Dispatch("VOICE_STATE_UPDATE", fluxergo.VoiceState{GuildID: "1", ChannelID: "11", UserID: "42", ConnectionID: "other"})
	s.Drag("12")
	eventually(t, "the Session is in 12", func() bool { return session.Channel().ID == "12" })
	for _, c := range session.Clients() {
		if c.UID != "" {
			t.Errorf("a client has the Voice identity %q", c.UID)
		}
	}
}
