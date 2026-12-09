package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/server"
)

const egressesOff = "An Owner turned off Egresses in Host settings."

// egressesOn has the Owner turn the Egress Feature switch on or off.
func (h *host) egressesOn(on bool) {
	h.t.Helper()
	if r := h.owner.setFeature("egress", on); r.code != http.StatusOK {
		h.t.Fatalf("turn Egresses on=%v: status = %d, body %s", on, r.code, r.msg)
	}
}

// wantOff checks that res is the 409 an Egress route answers while
// Egresses are off.
func wantOff(t *testing.T, what string, code int, body string) {
	t.Helper()
	if code != http.StatusConflict || !strings.Contains(body, egressesOff) {
		t.Errorf("%s: status = %d, body %s; want 409 with the reason", what, code, body)
	}
}

// tunnel opens a WebSocket to the tunnel with credential cred, and
// returns the status the Host answers.
func tunnel(t *testing.T, base, cred string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/api/v1/egress/tunnel", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	req.Header.Set("Authorization", "Bearer "+cred)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestWithEgressesOffEveryEgressRouteAnswers409AndOnAgainNothingIsLost(t *testing.T) {
	h := newHost(t)
	base := h.serveHTTP()
	bob, _ := h.addUser("bob")
	carol, _ := h.addUser("carol")
	e := h.owner.pairOffline("Home")
	shares := fmt.Sprintf("/api/v1/egresses/%d/shares", e.ID)
	if res := h.owner.do(http.MethodPost, shares, `{"username":"bob","maxDownloads":5}`); res.Code != http.StatusCreated {
		t.Fatalf("share with bob: status = %d, body %s", res.Code, res.Body)
	}
	token := h.owner.addEgress("Cabin")
	res := newClient(t, h.h).do(http.MethodPost, "/api/v1/egress/pair", mustJSON(map[string]string{"token": h.owner.addEgress("Attic")}))
	if res.Code != http.StatusCreated {
		t.Fatalf("pair the Attic: status = %d", res.Code)
	}
	cred := decodeAs[struct {
		Credential string `json:"credential"`
	}](t, res).Credential

	h.egressesOn(false)

	id := fmt.Sprintf("/api/v1/egresses/%d", e.ID)
	for _, rq := range []struct{ method, target, body string }{
		{http.MethodGet, "/api/v1/egresses", ""},
		{http.MethodPost, "/api/v1/egresses/pairings", `{"name":"Shed"}`},
		{http.MethodPatch, id, `{"paused":true}`},
		{http.MethodDelete, id, ""},
		{http.MethodGet, shares, ""},
		{http.MethodPost, shares, `{"username":"carol"}`},
		{http.MethodDelete, shares + "/2", ""},
		{http.MethodGet, id + "/uses", ""},
		{http.MethodPost, id + "/test", ""},
	} {
		res := h.owner.do(rq.method, rq.target, rq.body)
		wantOff(t, "the Owner: "+rq.method+" "+rq.target, res.Code, res.Body.String())
	}
	// Off comes before Permissions: carol may not pair one, but it's off.
	res = carol.do(http.MethodPost, "/api/v1/egresses/pairings", `{"name":"Shed"}`)
	wantOff(t, "carol pairs", res.Code, res.Body.String())
	// What an Egress calls: never a 401, which would make it give up.
	res = newClient(t, h.h).do(http.MethodPost, "/api/v1/egress/pair", mustJSON(map[string]string{"token": token}))
	wantOff(t, "pair the Cabin", res.Code, res.Body.String())
	if code := tunnel(t, base, cred); code != http.StatusConflict {
		t.Errorf("the Attic's tunnel: status = %d, want 409", code)
	}

	h.egressesOn(true)
	names := []string{}
	for _, e := range h.owner.egresses() {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, ", "); got != "Attic, Home" && got != "Home, Attic" {
		t.Errorf("on again: Egresses %s, want Home and the Attic", got)
	}
	if got := h.owner.shares(e.ID); len(got) != 1 || got[0].User.Username != "bob" || got[0].MaxDownloads == nil || *got[0].MaxDownloads != 5 {
		t.Errorf("on again: shares = %+v, want bob's, 5 a day", got)
	}
	if got := bob.egresses(); len(got) != 1 || !got[0].SharedWithYou {
		t.Errorf("on again: bob sees %+v, want Home shared with him", got)
	}
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/egress/pair", mustJSON(map[string]string{"token": token})); res.Code != http.StatusCreated {
		t.Errorf("on again, pair the Cabin: status = %d, want 201", res.Code)
	}
}

func TestAnEgressWaitsWhileEgressesAreOffAndReconnectsOnceOn(t *testing.T) {
	h := newHost(t)
	base := h.serveHTTP()
	data := t.TempDir()
	first := startEgress(t, base, h.owner.addEgress("Home"), data, "home")
	h.owner.waitForEgress("Home", connected)
	first.stop()
	h.owner.waitForEgress("Home", func(e egressBody) bool { return !e.Connected })

	h.egressesOn(false)
	again := startEgress(t, base, "", data, "home")
	select {
	case <-again.exited:
		t.Fatalf("the Egress gave up while Egresses were off: %v", again.err)
	case <-time.After(200 * time.Millisecond):
	}
	h.egressesOn(true)
	h.owner.waitForEgress("Home", connected)
}

func TestEgressesForcedOffStayOffWhateverTheSavedChoice(t *testing.T) {
	h := newHostWith(t, func(o *server.Options) {
		o.Features = feature.Overrides{feature.Egress: feature.ForcedOff}
	})
	f := h.owner.features()["egress"]
	if f.On || !f.Saved || !f.Forced || len(f.Notes) != 1 || f.Notes[0] != "Set by ACOUSTIC_BOT_EGRESS_ENABLED on this Host." || f.Name != "Egresses" {
		t.Errorf("forced off: %+v, want off, forced by ACOUSTIC_BOT_EGRESS_ENABLED, saved on", f)
	}
	res := h.owner.do(http.MethodGet, "/api/v1/egresses", "")
	if want := "ACOUSTIC_BOT_EGRESS_ENABLED turns off Egresses on this Host."; res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), want) {
		t.Errorf("list: status = %d, body %s; want 409 with %q", res.Code, res.Body, want)
	}
}

func TestTheWebUILearnsWhichFeaturesAreOn(t *testing.T) {
	h := newHost(t)
	about := func() map[string]switchBody { return aboutSwitches(t, newClient(t, h.h)) }
	if got := about(); !got["egress"].On || !got["password-reset"].On {
		t.Errorf("fresh Host: features = %v, want every one on", got)
	}
	h.egressesOn(false)
	if got := about(); got["egress"].On || !got["password-reset"].On {
		t.Errorf("Egresses off: features = %v", got)
	}
}

func TestWithEgressesOffTheYtDlpSettingsHideAndKeepThePickedEgress(t *testing.T) {
	h := newHost(t)
	e := h.owner.pairOffline("Home")
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/ytdlp", fmt.Sprintf(`{"channel":"stable","egressId":%d}`, e.ID)); res.Code != http.StatusOK {
		t.Fatalf("pick Home: status = %d, body %s", res.Code, res.Body)
	}
	h.egressesOn(false)
	if got := h.owner.ytdlp(); got.EgressID != nil {
		t.Errorf("off: egressId = %d, want none shown", *got.EgressID)
	}
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/ytdlp", `{"channel":"nightly","egressId":null}`); res.Code != http.StatusOK {
		t.Fatalf("off, save nightly: status = %d, body %s", res.Code, res.Body)
	}
	h.egressesOn(true)
	if got := h.owner.ytdlp(); got.Channel != "nightly" || got.EgressID == nil || *got.EgressID != e.ID {
		t.Errorf("on again: %+v, want nightly through Home", got)
	}
}
