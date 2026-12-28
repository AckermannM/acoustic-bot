package fluxer_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	fluxergo "github.com/invaliduser231/fluxer-go"
)

// connectAs connects with a nickname.
func connectAs(t *testing.T, s *fluxerfake.Server, nickname string) (voice.Session, voice.Renamer) {
	t.Helper()
	cfg := config(s)
	cfg.Nickname = nickname
	session, err := s.Platform().Connect(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Disconnect(context.Background()) })
	return session, session.(voice.Renamer)
}

// renames counts how often the bot asked for a nickname.
func renames(s *fluxerfake.Server) int {
	n := 0
	for _, r := range s.API.Requests() {
		if r.Method == http.MethodPatch && strings.HasSuffix(r.Path, "/members/@me") {
			n++
		}
	}
	return n
}

func TestTheNicknameIsSetInTheInstancesCommunityOnly(t *testing.T) {
	s := newServer(t)
	s.AddCommunity("2", "Others")
	_, renamer := connectAs(t, s, "DJ Bot")
	eventually(t, "the nickname is set", func() bool { return s.Nickname("1") == "DJ Bot" })
	renamer.SetNickname("Night DJ")
	eventually(t, "the nickname is changed", func() bool { return s.Nickname("1") == "Night DJ" })
	if got := s.Nickname("2"); got != "" {
		t.Errorf("nickname in the other community = %q, want none", got)
	}
	if got := renamer.NicknameProblem(); got != "" {
		t.Errorf("problem = %q, want none", got)
	}
}

func TestANicknameItHasAlreadyIsntAskedForAgain(t *testing.T) {
	s := newServer(t)
	nick := "DJ Bot"
	s.API.AddMember("1", fluxergo.Member{Nick: &nick, Roles: []string{},
		User: &fluxergo.User{ID: fluxerfake.BotID, Username: "music", Bot: true}})
	_, renamer := connectAs(t, s, "DJ Bot")
	renamer.SetNickname("Night DJ")
	eventually(t, "the nickname is changed", func() bool { return s.Nickname("1") == "Night DJ" })
	if got := renames(s); got != 1 {
		t.Errorf("the bot asked for a nickname %d times, want once", got)
	}
}

// Fluxer ignores the nickname then, without an error.
func TestABotThatMayNotChangeItsNicknameConnectsAndSaysSo(t *testing.T) {
	s := newServer(t)
	s.AllowNicknames("1", false)
	session, renamer := connectAs(t, s, "DJ Bot")
	eventually(t, "it says why", func() bool {
		return strings.Contains(renamer.NicknameProblem(), "isn't allowed to change its nickname")
	})
	if session.Channel().ID != "11" {
		t.Errorf("channel = %+v, want it connected all the same", session.Channel())
	}

	drain(session)
	s.AllowNicknames("1", true)
	eventually(t, "it takes the nickname once it may", func() bool { return s.Nickname("1") == "DJ Bot" })
	eventually(t, "the problem is gone", func() bool { return renamer.NicknameProblem() == "" })
	select {
	case <-session.Changes():
	case <-time.After(5 * time.Second):
		t.Error("the change wasn't signalled")
	}
}

func TestARefusedNicknameSaysWhy(t *testing.T) {
	for name, c := range map[string]struct {
		status     int
		code, says string
	}{
		"timed out": {http.StatusForbidden, "COMMUNICATION_DISABLED", "timed out"},
		"another":   {http.StatusBadRequest, "INVALID_FORM_BODY", "INVALID_FORM_BODY"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			s.API.FailOnce(fluxerfake.OwnMemberRoute, c.status, map[string]any{"code": c.code, "message": "no"})
			_, renamer := connectAs(t, s, "DJ Bot")
			eventually(t, "it says why", func() bool { return strings.Contains(renamer.NicknameProblem(), c.says) })
			// The next one works again.
			renamer.SetNickname("Night DJ")
			eventually(t, "the problem is gone", func() bool {
				return s.Nickname("1") == "Night DJ" && renamer.NicknameProblem() == ""
			})
		})
	}
}

func TestQuickRenamesWaitOutFluxersRateLimit(t *testing.T) {
	s := newServer(t)
	s.API.RateLimitOnce(fluxerfake.OwnMemberRoute, 0.5)
	_, renamer := connectAs(t, s, "DJ 0")
	eventually(t, "the bot asks for the first", func() bool { return renames(s) == 1 })
	for _, n := range strings.Split("DJ 1,DJ 2,DJ 3,DJ 4,DJ 5", ",") {
		renamer.SetNickname(n)
	}
	eventually(t, "the last one is set", func() bool { return s.Nickname("1") == "DJ 5" })
	if got := renames(s); got > 3 {
		t.Errorf("the bot asked %d times, want only for the first, again, and for the last", got)
	}
	if got := renamer.NicknameProblem(); got != "" {
		t.Errorf("problem = %q, want none", got)
	}
}
