package fluxer_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/fluxer"
	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// inside is what no error may repeat of an answer.
const inside = "Inside-Text"

// hugePage is an error page as a proxy might send it.
var hugePage = "<html>" + strings.Repeat(inside+" ", 10_000) + "</html>"

// checkOurs fails the test unless err is short and repeats nothing of what a
// server sent.
func checkOurs(t *testing.T, what string, err error, want string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: no error", what)
		return
	}
	text := err.Error()
	if len(text) > 250 {
		t.Errorf("%s: an error of %d bytes: %.250s…", what, len(text), text)
	}
	if strings.Contains(strings.ToLower(text), strings.ToLower(inside)) || strings.Contains(text, "127.0.0.1") {
		t.Errorf("%s: the error repeats what the server sent: %.250s", what, text)
	}
	if !strings.Contains(text, want) {
		t.Errorf("%s: err = %.250s, want it to say %q", what, text, want)
	}
}

// logTo returns the fake's Platform, with its log in out.
func logTo(s *fluxerfake.Server, out io.Writer) fluxer.Platform {
	p := s.Platform()
	p.Log = slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return p
}

// checkLog fails the test if out has a very long line.
func checkLog(t *testing.T, out *logged) {
	t.Helper()
	for line := range strings.Lines(out.String()) {
		if len(line) > 2000 {
			t.Errorf("a log line of %d bytes: %.200s…", len(line), line)
		}
	}
}

func TestAnErrorPageIsntRepeated(t *testing.T) {
	t.Parallel()
	for _, route := range []string{
		"GET /v1/users/@me", "GET /v1/users/@me/guilds", "GET /v1/guilds/{guild}/channels",
		"GET /v1/guilds/{guild}", "GET /v1/guilds/{guild}/roles", "GET /v1/guilds/{guild}/members/{user}",
	} {
		s := newServer(t)
		s.API.FailOnce(route, http.StatusInternalServerError, hugePage)
		_, err := s.Platform().CheckAccount(t.Context(), s.Address, fluxerfake.Token)
		checkOurs(t, "check, "+route, err, "status 500")
	}

	s := newServer(t)
	s.API.FailOnce("GET /v1/guilds/{guild}", http.StatusInternalServerError, hugePage)
	_, err := s.Platform().Connect(t.Context(), config(s))
	checkOurs(t, "connect", err, "status 500")
	if voice.Permanent(err) {
		t.Errorf("connect: err = %v, want one worth another attempt", err)
	}

	var out logged
	session, err := logTo(s, &out).Connect(t.Context(), config(s))
	if err != nil {
		t.Fatal(err)
	}
	const messages = "POST /v1/channels/{channel}/messages"
	s.API.FailOnce(messages, http.StatusInternalServerError, hugePage)
	checkOurs(t, "announce", session.SendChannelMessage(t.Context(), "hi"), "status 500")
	s.API.FailOnce(messages, http.StatusInternalServerError, hugePage)
	checkOurs(t, "reply", session.Reply(t.Context(), voice.Message{ChannelID: "11"}, "hi"), "status 500")

	// One with a code of Fluxer's own, or what passes for one.
	s.API.FailOnce(messages, http.StatusForbidden, map[string]any{"code": "MISSING_PERMISSIONS", "message": hugePage})
	checkOurs(t, "a code", session.SendChannelMessage(t.Context(), "hi"), "status 403 (MISSING_PERMISSIONS)")
	s.API.FailOnce(messages, http.StatusForbidden, map[string]any{"code": hugePage})
	checkOurs(t, "a false code", session.SendChannelMessage(t.Context(), "hi"), "status 403")

	// The nickname and who writes are looked up in the background.
	renamer := session.(voice.Renamer)
	s.API.FailOnce(fluxerfake.OwnMemberRoute, http.StatusBadRequest, map[string]any{"code": hugePage})
	renamer.SetNickname("Night DJ")
	eventually(t, "the nickname is refused", func() bool { return renamer.NicknameProblem() != "" })
	if got := renamer.NicknameProblem(); len(got) > 250 || strings.Contains(got, inside) {
		t.Errorf("nickname problem = %.250s, want it in words of our own", got)
	}
	anna := s.AddPerson("1", "501", "anna", "")
	s.API.FailOnce("GET /v1/guilds/{guild}/members/{user}", http.StatusInternalServerError, hugePage)
	s.SayDirectly(anna, "!help")
	eventually(t, "the failed look-up is logged", func() bool { return strings.Contains(out.String(), "who sent a direct message") })
	if err := session.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkLog(t, &out)
}

func TestACodeOfARefusedJoinIsntRepeatedUnlessItIsOne(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.RefuseVoice("VOICE_" + hugePage)
	_, err := s.Platform().Connect(t.Context(), config(s))
	checkOurs(t, "connect", err, "refused the voice channel")
}

// Whoever enters an address decides what the Host asks next, which may be a
// server only the Host can reach.
func TestADiscoveryDocumentThatPointsElsewhereGivesNothingAway(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		want   string
	}{
		"an error page": {func(w http.ResponseWriter, _ *http.Request) { http.Error(w, hugePage, http.StatusInternalServerError) }, "status 500"},
		"a page":        {func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, hugePage) }, "didn't answer as Fluxer does"},
		"other JSON":    {func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintf(w, "[%q]", hugePage) }, "didn't answer as Fluxer does"},
		"a redirect to where": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "http://"+inside+".invalid/")
			w.WriteHeader(http.StatusFound)
		}, "can't be reached"},
		"a dropped request": {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, "can't be reached"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			elsewhere := httptest.NewServer(c.answer)
			defer elsewhere.Close()
			address := discoveryFor(t, elsewhere.URL+"/"+inside+"?x=", "ws://127.0.0.1:1/"+inside)
			_, err := fluxer.Platform{}.CheckAccount(t.Context(), address, "token")
			checkOurs(t, "check", err, c.want)
			_, err = fluxer.Platform{}.Connect(t.Context(), voice.Config{Address: address, Identity: "token", Community: "1", ChannelID: "11"})
			checkOurs(t, "connect", err, c.want)
		})
	}

	// The address itself may lead elsewhere, too.
	front := httptest.NewServer(http.RedirectHandler("http://127.0.0.1:1/"+inside, http.StatusFound))
	defer front.Close()
	_, err := fluxer.Platform{}.CheckAccount(t.Context(), front.URL, "token")
	checkOurs(t, "a redirected discovery", err, "can't be reached")

	address := discoveryFor(t, "http://127.0.0.1:1/"+strings.Repeat(inside, 1000), "ws://127.0.0.1:1")
	_, err = fluxer.Platform{}.CheckAccount(t.Context(), address, "token")
	checkOurs(t, "a huge address", err, "")
}

// discoveryFor serves a discovery document with these addresses and returns
// where.
func discoveryFor(t *testing.T, api, gateway string) string {
	t.Helper()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"endpoints": map[string]string{"api_public": api, "gateway": gateway}})
	}))
	t.Cleanup(front.Close)
	return front.URL
}

// The gateway gives a reason in its own words when it closes the connection
// for good.
func TestAClosedGatewayIsExplainedByItsCode(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	session := connect(t, s)
	s.CloseGateway(4010, inside)
	err := waitEnded(t, session)
	checkOurs(t, "the Session", err, "4010")
	if !voice.Permanent(err) {
		t.Errorf("Err = %v, want a permanent one", err)
	}
}

// An event that can't be read may hold anything.
func TestAnUnreadableEventIsLoggedInShort(t *testing.T) {
	t.Parallel()
	var out logged
	s := newServer(t)
	session, err := logTo(s, &out).Connect(t.Context(), config(s))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Disconnect(t.Context()) }()
	s.API.Dispatch("GUILD_ROLE_UPDATE", map[string]any{"guild_id": "1", "role": map[string]any{"id": "1", "permissions": hugePage[:20_000]}})
	eventually(t, "it is logged", func() bool { return strings.Contains(out.String(), "couldn't handle an event") })
	checkLog(t, &out)
}
