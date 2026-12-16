package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// appBody is a Companion App grant as My apps lists it. Token is set
// only in the answer that creates a personal token.
type appBody struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Scopes    []string `json:"scopes"`
	Instances []int64  `json:"instances"`
	CreatedAt string   `json:"createdAt"`
	LastUsed  *string  `json:"lastUsedAt"`
	Token     string   `json:"token"`
}

// personalToken has c create a personal token with scopes, for instances
// (none = all), and returns the grant with its token.
func (c *client) personalToken(name string, scopes []string, instances ...int64) appBody {
	c.t.Helper()
	body := map[string]any{"name": name, "scopes": scopes}
	if len(instances) > 0 {
		body["instances"] = instances
	}
	res := c.do(http.MethodPost, "/api/v1/apps", mustJSON(body))
	if res.Code != http.StatusCreated {
		c.t.Fatalf("create a personal token: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[appBody](c.t, res)
}

// app returns a Companion App that calls h's API with token.
func (h *host) app(token string) *client {
	return &client{t: h.t, h: h.h, bearer: token}
}

func TestATokenDoesWhatItsScopesAdmit(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.joinAs(h.owner, lounge)
	base := fmt.Sprintf("/api/v1/instances/%d", lounge.ID)

	board := h.app(h.owner.personalToken("Soundboard", []string{"sounds:play"}).Token)
	if code := playSound(board, h.rimshot, lounge.ID); code != http.StatusOK {
		t.Errorf("sounds:play plays a Sound: status = %d, want 200", code)
	}
	h.waitSound(lounge.ID, "Rimshot")
	if res := board.do(http.MethodPost, base+"/next", ""); res.Code != http.StatusForbidden {
		t.Errorf("sounds:play skips: status = %d, want 403", res.Code)
	}

	remote := h.app(h.owner.personalToken("Remote", []string{"playback:control"}).Token)
	if res := remote.do(http.MethodPost, base+"/next", ""); res.Code != http.StatusOK {
		t.Errorf("playback:control skips: status = %d, body %s; want 200", res.Code, res.Body)
	}
	if code := playSound(remote, h.rimshot, lounge.ID); code != http.StatusForbidden {
		t.Errorf("playback:control plays a Sound: status = %d, want 403", code)
	}
}

func TestARouteWithoutAScopeRefusesEveryToken(t *testing.T) {
	h := newHost(t)
	all := h.app(h.owner.personalToken("Everything", []string{"sounds:read", "sounds:play", "playback:read", "playback:control"}).Token)
	for _, rt := range []struct{ method, target, body string }{
		{http.MethodPost, "/api/v1/tracks", ""},
		{http.MethodPost, "/api/v1/sounds", ""},
		{http.MethodGet, "/api/v1/playlists", ""},
		{http.MethodGet, "/api/v1/users", ""},
		{http.MethodGet, "/api/v1/apps", ""},
		{http.MethodPost, "/api/v1/apps", `{"name":"More","scopes":["sounds:play"]}`},
		{http.MethodGet, "/api/v1/session", ""},
		{http.MethodPost, "/api/v1/link-jobs/1/cancel", ""},
		{http.MethodPost, "/api/v1/instances/1/streams/1/confirm", "{}"},
		{http.MethodPost, "/api/v1/instances/1/downloads/1/confirm", "{}"},
	} {
		if res := all.do(rt.method, rt.target, rt.body); res.Code != http.StatusForbidden {
			t.Errorf("%s %s with a token: status = %d, want 403", rt.method, rt.target, res.Code)
		}
	}
	if !strings.Contains(h.owner.do(http.MethodGet, "/api/v1/apps", "").Body.String(), "Everything") {
		t.Error("the Owner's session doesn't list the token")
	}
}

func TestATokenHasItsUsersRightsAsTheyAreNow(t *testing.T) {
	h := newHost(t)
	_, base, tr := h.connectedWithTracks("A")
	h.mustDo(http.MethodPost, base+"/queue", trackJSON(tr["A"]))
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), bobUser))
	res := h.owner.do(http.MethodPost, "/api/v1/roles", `{"name":"DJ","permissions":["playback.control"]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create Role: status = %d", res.Code)
	}
	dj := h.grant(toUser(decodeAs[roleBody](t, res), bobUser))
	remote := h.app(bob.personalToken("Remote", []string{"playback:control"}).Token)

	if res := remote.do(http.MethodPost, base+"/pause", ""); res.Code != http.StatusOK {
		t.Fatalf("pause with the DJ Role: status = %d, body %s", res.Code, res.Body)
	}
	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/grants/%d", dj.ID), "")
	if res := remote.do(http.MethodPost, base+"/resume", ""); res.Code != http.StatusForbidden {
		t.Errorf("resume once bob lost the DJ Role: status = %d, want 403", res.Code)
	}
}

func TestARevokedTokenOrOneOfADeletedUserIsUnknown(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), bobUser))
	kept := bob.personalToken("Kept", []string{"playback:read"})
	revoked := bob.personalToken("Revoked", []string{"playback:read"})

	if res := bob.do(http.MethodDelete, fmt.Sprintf("/api/v1/apps/%d", revoked.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("revoke: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.app(revoked.Token).do(http.MethodGet, "/api/v1/instances", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("a revoked token: status = %d, want 401", res.Code)
	}
	if res := h.app(kept.Token).do(http.MethodGet, "/api/v1/instances", ""); res.Code != http.StatusOK {
		t.Errorf("the other token: status = %d, want 200", res.Code)
	}
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/apps/%d", kept.ID), ""); res.Code != http.StatusNotFound {
		t.Errorf("revoke someone else's app: status = %d, want 404", res.Code)
	}
	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/users/%d", bobUser.ID), "")
	if res := h.app(kept.Token).do(http.MethodGet, "/api/v1/instances", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("the token of a deleted User: status = %d, want 401", res.Code)
	}
	if res := h.app("acb_made-up").do(http.MethodGet, "/api/v1/instances", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("a made-up token: status = %d, want 401", res.Code)
	}
}

func TestAGrantLimitedToAnInstanceWorksThereOnly(t *testing.T) {
	h := newSoundHost(t)
	a := h.connected(loungeJSON)
	b := h.connected(`{"name":"Other","nickname":"Other Bot","serverAddress":"ts2.example.org"}`)
	h.joinAs(h.owner, a)
	app := h.app(h.owner.personalToken("Lounge deck", []string{"sounds:play", "playback:read", "playback:control"}, a.ID).Token)

	if code := playSound(app, h.rimshot, a.ID); code != http.StatusOK {
		t.Errorf("play on A: status = %d, want 200", code)
	}
	refusals := map[string]string{}
	for what, id := range map[string]int64{"B": b.ID, "an unknown Instance": 999} {
		res := app.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.rimshot), fmt.Sprintf(`{"instance":%d}`, id))
		if res.Code != http.StatusForbidden {
			t.Errorf("play on %s: status = %d, want 403", what, res.Code)
		}
		refusals[what] = res.Body.String()
		for _, rt := range []struct{ method, path string }{{http.MethodGet, ""}, {http.MethodPost, "/pause"}} {
			if res := app.do(rt.method, fmt.Sprintf("/api/v1/instances/%d%s", id, rt.path), ""); res.Code != http.StatusForbidden {
				t.Errorf("%s %s on %s: status = %d, want 403", rt.method, rt.path, what, res.Code)
			}
		}
	}
	if refusals["B"] != refusals["an unknown Instance"] {
		t.Errorf("refusals differ: %q and %q; want the same", refusals["B"], refusals["an unknown Instance"])
	}
	res := app.do(http.MethodGet, "/api/v1/instances", "")
	if got := decodeAs[[]instanceBody](t, res); len(got) != 1 || got[0].ID != a.ID {
		t.Errorf("listed Instances = %+v, want A only", got)
	}
}

func TestWhereIAmIgnoresInstancesOutsideTheAppsGrant(t *testing.T) {
	h := newSoundHost(t)
	b := h.connected(inMusicJSON)
	a := h.connected(inMusic2JSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	h.linkAndJoin(pu, map[string]string{"uid-pat": "2"})
	deck := h.app(pat.personalToken("Deck", []string{"sounds:play"}, a.ID).Token)

	// B has the lower ID, so pat's session would play there.
	h.mustPlayOn(playWhereIAm(deck, h.rimshot), a.ID, "Rimshot")
	if s := h.get(b.ID).Status.Sound; s != nil {
		t.Errorf("B plays %+v, want no Sound", s)
	}
}

func TestATokenIsJudgedAloneEvenWithASessionCookie(t *testing.T) {
	h := newHost(t)
	both := *h.owner
	both.bearer = h.owner.personalToken("Reader", []string{"playback:read"}).Token
	if res := both.do(http.MethodGet, "/api/v1/users", ""); res.Code != http.StatusForbidden {
		t.Errorf("the Owner's cookie with a playback:read token lists Users: status = %d, want 403", res.Code)
	}
	if res := both.do(http.MethodGet, "/api/v1/instances", ""); res.Code != http.StatusOK {
		t.Errorf("the token lists Instances: status = %d, want 200", res.Code)
	}
}

func TestATokenIsShownOnceAndItsUseIsRecorded(t *testing.T) {
	h := newHost(t)
	created := h.owner.personalToken("Script", []string{"playback:read"})
	if !strings.HasPrefix(created.Token, "acb_") || len(created.Token) < len("acb_")+43 {
		t.Errorf("token = %q, want acb_ and at least 256 bits", created.Token)
	}
	if created.Kind != "personal" || created.Instances != nil || created.LastUsed != nil {
		t.Errorf("created = %+v, want a personal token for all Instances, never used", created)
	}

	h.app(created.Token).do(http.MethodGet, "/api/v1/instances", "")
	res := h.owner.do(http.MethodGet, "/api/v1/apps", "")
	if strings.Contains(res.Body.String(), created.Token) {
		t.Errorf("My apps shows the token: %s", res.Body)
	}
	apps := decodeAs[[]appBody](t, res)
	if len(apps) != 1 || apps[0].Name != "Script" || apps[0].LastUsed == nil || apps[0].Token != "" {
		t.Errorf("My apps = %+v, want Script, used, without its token", apps)
	}
	if !slices.Equal(apps[0].Scopes, []string{"playback:read"}) {
		t.Errorf("scopes = %v, want playback:read", apps[0].Scopes)
	}
}

func TestCreatingATokenNeedsAuthoriseMyOwnAndSaneScopes(t *testing.T) {
	h := newHost(t)
	sam, _ := h.addUser("sam")
	if res := sam.do(http.MethodPost, "/api/v1/apps", `{"name":"Mine","scopes":["sounds:play"]}`); res.Code != http.StatusForbidden {
		t.Errorf("without authorise my own: status = %d, want 403", res.Code)
	}
	for _, body := range []string{
		`{"name":"","scopes":["sounds:play"]}`,
		`{"name":"Mine","scopes":[]}`,
		`{"name":"Mine","scopes":["library:write"]}`,
	} {
		if res := h.owner.do(http.MethodPost, "/api/v1/apps", body); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", body, res.Code)
		}
	}
	if res := h.owner.do(http.MethodPost, "/api/v1/apps", `{"name":"Mine","scopes":["sounds:play"],"instances":[999]}`); res.Code != http.StatusNotFound {
		t.Errorf("an unknown Instance: status = %d, want 404", res.Code)
	}
}

func TestCompanionAppsOffRefusesTokensWith409AndKeepsThem(t *testing.T) {
	h := newHost(t)
	app := h.app(h.owner.personalToken("Script", []string{"playback:read"}).Token)
	if f := h.owner.setFeature("companion-apps", false); f.code != http.StatusOK {
		t.Fatalf("switch off: status = %d, body %s", f.code, f.msg)
	}

	res := app.do(http.MethodGet, "/api/v1/instances", "")
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "turned off Companion Apps") {
		t.Errorf("a token while off: status = %d, body %s; want 409 with the reason", res.Code, res.Body)
	}
	if res := h.app("acb_made-up").do(http.MethodGet, "/api/v1/instances", ""); res.Code != http.StatusConflict {
		t.Errorf("an unknown token while off: status = %d, want 409", res.Code)
	}
	if res := h.owner.do(http.MethodGet, "/api/v1/instances", ""); res.Code != http.StatusOK {
		t.Errorf("a session while off: status = %d, want 200", res.Code)
	}
	if res := h.owner.do(http.MethodPost, "/api/v1/apps", `{"name":"New","scopes":["sounds:play"]}`); res.Code != http.StatusConflict {
		t.Errorf("create a token while off: status = %d, want 409", res.Code)
	}

	h.owner.setFeature("companion-apps", true)
	if res := app.do(http.MethodGet, "/api/v1/instances", ""); res.Code != http.StatusOK {
		t.Errorf("the token once back on: status = %d, want 200", res.Code)
	}
}

func TestAuthorisingAndRevokingAppsAreLogged(t *testing.T) {
	h := newHost(t)
	app := h.owner.personalToken("Stream Deck", []string{"sounds:play"})
	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/apps/%d", app.ID), "")
	h.wantActivity(
		"alice app.authorised Stream Deck",
		"alice app.revoked Stream Deck",
	)
}

func TestATokenPassesTheCrossOriginProtection(t *testing.T) {
	h := newHost(t)
	_, base, tr := h.connectedWithTracks("A")
	h.mustDo(http.MethodPost, base+"/queue", trackJSON(tr["A"]))
	app := h.app(h.owner.personalToken("Script", []string{"playback:control"}).Token)
	// A script sends neither Origin nor Sec-Fetch-Site.
	if res := app.do(http.MethodPost, base+"/pause", ""); res.Code != http.StatusOK {
		t.Errorf("POST with a token and no Origin: status = %d, body %s; want 200", res.Code, res.Body)
	}
	if res := app.do(http.MethodPost, base+"/resume", "", "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"); res.Code != http.StatusForbidden {
		t.Errorf("POST from another site: status = %d, want 403", res.Code)
	}
}
