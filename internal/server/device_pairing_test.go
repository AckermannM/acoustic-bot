package server_test

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// deviceCodeBody is the answer to an app asking to pair.
type deviceCodeBody struct {
	DeviceCode      string `json:"deviceCode"`
	UserCode        string `json:"userCode"`
	VerificationURL string `json:"verificationUrl"`
	ExpiresIn       int    `json:"expiresIn"`
	Interval        int    `json:"interval"`
}

// pollBody is the answer to an app polling for its token.
type pollBody struct {
	Status   string `json:"status"`
	Interval int    `json:"interval"`
	Token    string `json:"token"`
}

// deviceRequestBody is a pairing request as the web UI's pair page shows it.
type deviceRequestBody struct {
	UserCode string   `json:"userCode"`
	Name     string   `json:"name"`
	Scopes   []string `json:"scopes"`
}

// requestDeviceCode has an app named name ask h to pair with scopes.
func (h *host) requestDeviceCode(name string, scopes ...string) deviceCodeBody {
	h.t.Helper()
	res := newClient(h.t, h.h).do(http.MethodPost, "/api/v1/apps/device-codes", mustJSON(map[string]any{"name": name, "scopes": scopes}))
	if res.Code != http.StatusOK {
		h.t.Fatalf("request a device code: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[deviceCodeBody](h.t, res)
}

// poll has the app holding code ask once for its token, after waiting
// the interval.
func (h *host) poll(code deviceCodeBody) pollBody {
	h.t.Helper()
	h.clock.add(time.Duration(code.Interval) * time.Second)
	return h.pollNow(code)
}

// pollNow has the app holding code ask for its token without waiting.
func (h *host) pollNow(code deviceCodeBody) pollBody {
	h.t.Helper()
	res := newClient(h.t, h.h).do(http.MethodPost, "/api/v1/apps/device-codes/token", mustJSON(map[string]any{"deviceCode": code.DeviceCode}))
	if res.Code != http.StatusOK {
		h.t.Fatalf("poll: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[pollBody](h.t, res)
}

// approve has c approve the pairing userCode with scopes, on instances
// (none for all).
func (c *client) approve(userCode string, scopes []string, instances ...int64) *httpResult {
	c.t.Helper()
	body := map[string]any{"scopes": scopes}
	if len(instances) > 0 {
		body["instances"] = instances
	}
	res := c.do(http.MethodPost, "/api/v1/apps/device-codes/"+userCode+"/approve", mustJSON(body))
	return &httpResult{code: res.Code, body: res.Body.String()}
}

type httpResult struct {
	code int
	body string
}

func TestAnAppPairsWithADeviceCodeAndGetsWhatWasApproved(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.joinAs(h.owner, lounge)
	other := h.connected(`{"name":"Other","nickname":"Other Bot","serverAddress":"ts2.example.org"}`)

	code := h.requestDeviceCode("Stream Deck", "sounds:play", "playback:read", "playback:control")
	if !regexp.MustCompile(`^[BCDFGHJKLMNPQRSTVWXZ]{4}-[BCDFGHJKLMNPQRSTVWXZ]{4}$`).MatchString(code.UserCode) {
		t.Errorf("user code = %q, want XXXX-XXXX from the unambiguous alphabet", code.UserCode)
	}
	if want := "https://music.example.org/pair?code=" + code.UserCode; code.VerificationURL != want {
		t.Errorf("verification URL = %q, want %q", code.VerificationURL, want)
	}
	if code.ExpiresIn != 600 || code.Interval != 5 || len(code.DeviceCode) < 43 {
		t.Errorf("code = %+v, want a secret device code, 600 s to live and a 5 s interval", code)
	}

	if got := h.poll(code); got.Status != "pending" || got.Token != "" {
		t.Errorf("poll before approval = %+v, want pending", got)
	}

	res := h.owner.do(http.MethodGet, "/api/v1/apps/device-codes/"+code.UserCode, "")
	if res.Code != http.StatusOK {
		t.Fatalf("show the request: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[deviceRequestBody](t, res); got.Name != "Stream Deck" || !slices.Equal(got.Scopes, []string{"sounds:play", "playback:read", "playback:control"}) {
		t.Errorf("request = %+v, want Stream Deck with its three scopes", got)
	}
	if r := h.owner.approve(code.UserCode, []string{"sounds:play", "playback:read"}, lounge.ID); r.code != http.StatusCreated {
		t.Fatalf("approve: status = %d, body %s", r.code, r.body)
	}

	got := h.poll(code)
	if got.Status != "approved" || got.Token == "" {
		t.Fatalf("poll after approval = %+v, want the token", got)
	}
	app := h.app(got.Token)
	if code := playSound(app, h.rimshot, lounge.ID); code != http.StatusOK {
		t.Errorf("play on the approved Instance: status = %d, want 200", code)
	}
	if code := playSound(app, h.rimshot, other.ID); code != http.StatusForbidden {
		t.Errorf("play on another Instance: status = %d, want 403", code)
	}
	if res := app.do(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/pause", lounge.ID), ""); res.Code != http.StatusForbidden {
		t.Errorf("pause with playback:control, not kept: status = %d, want 403", res.Code)
	}
	apps := decodeAs[[]appBody](t, h.owner.do(http.MethodGet, "/api/v1/apps", ""))
	if len(apps) != 1 || apps[0].Name != "Stream Deck" || apps[0].Kind != "paired" || !slices.Equal(apps[0].Instances, []int64{lounge.ID}) {
		t.Errorf("My apps = %+v, want Stream Deck paired on the Lounge", apps)
	}

	if again := h.poll(code); again.Token != "" || again.Status != "expired" {
		t.Errorf("a second poll = %+v, want expired, without the token", again)
	}
}

func TestPollingFasterThanTheIntervalAnswersSlowDown(t *testing.T) {
	h := newHost(t)
	code := h.requestDeviceCode("Stream Deck", "sounds:play")

	h.clock.add(2 * time.Second)
	if got := h.pollNow(code); got.Status != "slow_down" || got.Interval != 10 {
		t.Errorf("a poll 2 s in = %+v, want slow_down to 10 s", got)
	}
	h.clock.add(6 * time.Second)
	if got := h.pollNow(code); got.Status != "slow_down" {
		t.Errorf("a poll 6 s after a slow_down to 10 s = %+v, want slow_down", got)
	}
	h.clock.add(15 * time.Second)
	if got := h.pollNow(code); got.Status != "pending" {
		t.Errorf("a poll after waiting = %+v, want pending", got)
	}
}

func TestADeniedPairingAnswersDenied(t *testing.T) {
	h := newHost(t)
	code := h.requestDeviceCode("Stream Deck", "sounds:play")
	if res := h.owner.do(http.MethodPost, "/api/v1/apps/device-codes/"+code.UserCode+"/deny", ""); res.Code != http.StatusNoContent {
		t.Fatalf("deny: status = %d, body %s", res.Code, res.Body)
	}
	if got := h.poll(code); got.Status != "denied" || got.Token != "" {
		t.Errorf("poll after denial = %+v, want denied", got)
	}
	if r := h.owner.approve(code.UserCode, []string{"sounds:play"}); r.code != http.StatusNotFound {
		t.Errorf("approve after denial: status = %d, want 404", r.code)
	}
}

func TestADeviceCodeExpiresAfterTenMinutes(t *testing.T) {
	h := newHost(t)
	code := h.requestDeviceCode("Stream Deck", "sounds:play")
	h.clock.add(10 * time.Minute)
	if got := h.pollNow(code); got.Status != "expired" {
		t.Errorf("poll after 10 min = %+v, want expired", got)
	}
	if r := h.owner.approve(code.UserCode, []string{"sounds:play"}); r.code != http.StatusNotFound {
		t.Errorf("approve after 10 min: status = %d, want 404", r.code)
	}
}

func TestApprovingScopesTheAppDidntAskForIsRefused(t *testing.T) {
	h := newHost(t)
	code := h.requestDeviceCode("Stream Deck", "sounds:play")
	if r := h.owner.approve(code.UserCode, []string{"sounds:play", "playback:control"}); r.code != http.StatusBadRequest {
		t.Errorf("approve with playback:control too: status = %d, want 400", r.code)
	}
	// The refusal leaves the request waiting for a right answer.
	if r := h.owner.approve(code.UserCode, []string{"sounds:play"}); r.code != http.StatusCreated {
		t.Errorf("approve what was asked for: status = %d, body %s; want 201", r.code, r.body)
	}
}

func TestAnsweringAPairingNeedsAuthoriseMyOwn(t *testing.T) {
	h := newHost(t)
	sam, _ := h.addUser("sam")
	code := h.requestDeviceCode("Stream Deck", "sounds:play")
	if res := sam.do(http.MethodGet, "/api/v1/apps/device-codes/"+code.UserCode, ""); res.Code != http.StatusForbidden {
		t.Errorf("show: status = %d, want 403", res.Code)
	}
	if r := sam.approve(code.UserCode, []string{"sounds:play"}); r.code != http.StatusForbidden {
		t.Errorf("approve: status = %d, want 403", r.code)
	}
	if res := sam.do(http.MethodPost, "/api/v1/apps/device-codes/"+code.UserCode+"/deny", ""); res.Code != http.StatusForbidden {
		t.Errorf("deny: status = %d, want 403", res.Code)
	}
	if got := h.poll(code); got.Status != "pending" {
		t.Errorf("poll = %+v, want still pending", got)
	}
}

func TestAUserCodeIsTakenInAnyCaseWithOrWithoutItsDash(t *testing.T) {
	h := newHost(t)
	code := h.requestDeviceCode("Stream Deck", "sounds:play")
	typed := strings.ToLower(strings.ReplaceAll(code.UserCode, "-", ""))
	if res := h.owner.do(http.MethodGet, "/api/v1/apps/device-codes/"+typed, ""); res.Code != http.StatusOK {
		t.Errorf("show %q: status = %d, want 200", typed, res.Code)
	}
}

func TestTooManyWrongUserCodesAreRefused(t *testing.T) {
	h := newHost(t)
	code := h.requestDeviceCode("Stream Deck", "sounds:play")
	refused := false
	for range 20 {
		if res := h.owner.do(http.MethodGet, "/api/v1/apps/device-codes/BBBB-BBBB", ""); res.Code == http.StatusTooManyRequests {
			refused = true
			break
		}
	}
	if !refused {
		t.Fatal("20 wrong codes were never refused")
	}
	if res := h.owner.do(http.MethodGet, "/api/v1/apps/device-codes/"+code.UserCode, ""); res.Code != http.StatusTooManyRequests {
		t.Errorf("the right code right after: status = %d, want 429", res.Code)
	}
}

func TestTooManyDeviceCodeRequestsFromOneClientAreRefused(t *testing.T) {
	h := newHost(t)
	app := newClient(t, h.h)
	refused := false
	for range 50 {
		if res := app.do(http.MethodPost, "/api/v1/apps/device-codes", `{"name":"Spam","scopes":["sounds:play"]}`); res.Code == http.StatusTooManyRequests {
			refused = true
			break
		}
	}
	if !refused {
		t.Error("50 requests from one client were never refused")
	}
}

func TestCompanionAppsOffRefusesPairingAndDropsPendingCodes(t *testing.T) {
	h := newHost(t)
	code := h.requestDeviceCode("Stream Deck", "sounds:play")
	h.owner.setFeature("companion-apps", false)

	for _, rt := range []struct{ method, target, body string }{
		{http.MethodPost, "/api/v1/apps/device-codes", `{"name":"Deck","scopes":["sounds:play"]}`},
		{http.MethodPost, "/api/v1/apps/device-codes/token", mustJSON(map[string]string{"deviceCode": code.DeviceCode})},
		{http.MethodGet, "/api/v1/apps/device-codes/" + code.UserCode, ""},
		{http.MethodPost, "/api/v1/apps/device-codes/" + code.UserCode + "/approve", `{"scopes":["sounds:play"]}`},
		{http.MethodPost, "/api/v1/apps/device-codes/" + code.UserCode + "/deny", ""},
	} {
		if res := h.owner.do(rt.method, rt.target, rt.body); res.Code != http.StatusConflict {
			t.Errorf("%s %s while off: status = %d, want 409", rt.method, rt.target, res.Code)
		}
	}

	h.owner.setFeature("companion-apps", true)
	if got := h.poll(code); got.Status != "expired" {
		t.Errorf("poll once back on = %+v, want expired", got)
	}
	if res := h.owner.do(http.MethodGet, "/api/v1/apps/device-codes/"+code.UserCode, ""); res.Code != http.StatusNotFound {
		t.Errorf("show once back on: status = %d, want 404", res.Code)
	}
}
