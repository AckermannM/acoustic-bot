package server_test

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/server"
)

type featureBody struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	On          bool     `json:"on"`
	Saved       bool     `json:"saved"`
	Forced      bool     `json:"forced"`
	Notes       []string `json:"notes"`
}

const featuresPath = "/api/v1/settings/features"

func (c *client) features() map[string]featureBody {
	c.t.Helper()
	res := c.do(http.MethodGet, featuresPath, "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("GET features: status = %d, body %s", res.Code, res.Body)
	}
	out := map[string]featureBody{}
	for _, f := range decodeAs[[]featureBody](c.t, res) {
		out[f.Key] = f
	}
	return out
}

func (c *client) setFeature(key string, on bool) *featureResult {
	c.t.Helper()
	body := `{"on":false}`
	if on {
		body = `{"on":true}`
	}
	res := c.do(http.MethodPut, featuresPath+"/"+key, body)
	return &featureResult{code: res.Code, msg: res.Body.String()}
}

// switchBody is a Feature switch as /about tells the web UI of it.
type switchBody struct {
	On     bool   `json:"on"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Forced bool   `json:"forced"`
}

// aboutSwitches reads every Feature switch from /about as c.
func aboutSwitches(t *testing.T, c *client) map[string]switchBody {
	t.Helper()
	return decodeAs[struct {
		Features map[string]switchBody `json:"features"`
	}](t, c.do(http.MethodGet, "/api/v1/about", "")).Features
}

type featureResult struct {
	code int
	msg  string
}

func TestHostSettingsHoldersTurnPasswordResetByEmailOffAndOn(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	if res := bob.do(http.MethodGet, featuresPath, ""); res.Code != http.StatusForbidden {
		t.Errorf("bob without edit Host settings reads: status = %d, want 403", res.Code)
	}
	if r := bob.setFeature("password-reset", false); r.code != http.StatusForbidden {
		t.Errorf("bob without edit Host settings switches: status = %d, want 403", r.code)
	}
	h.grant(toUser(h.role("Admin"), bobUser))

	f := bob.features()["password-reset"]
	want := featureBody{
		Key: "password-reset", Name: "password reset by email", Description: f.Description,
		On: true, Saved: true, Notes: []string{"On, but SMTP isn't set up."},
	}
	if !reflect.DeepEqual(f, want) || f.Description == "" {
		t.Errorf("fresh Host: %+v, want %+v", f, want)
	}

	if r := bob.setFeature("password-reset", false); r.code != http.StatusOK {
		t.Fatalf("turn off: status = %d, body %s", r.code, r.msg)
	}
	if f := bob.features()["password-reset"]; f.On || f.Saved {
		t.Errorf("turned off: %+v", f)
	}
	if r := bob.setFeature("password-reset", true); r.code != http.StatusOK {
		t.Fatalf("turn on: status = %d, body %s", r.code, r.msg)
	}
	if f := bob.features()["password-reset"]; !f.On {
		t.Errorf("turned on again: %+v", f)
	}
	h.wantActivity("bob feature.turned_off password reset by email", "bob feature.turned_on password reset by email")

	if r := bob.setFeature("teleport", false); r.code != http.StatusNotFound {
		t.Errorf("an unknown switch: status = %d, want 404", r.code)
	}
	if res := bob.do(http.MethodPut, featuresPath+"/password-reset", `{}`); res.Code != http.StatusBadRequest {
		t.Errorf("no on: status = %d, want 400", res.Code)
	}
}

func TestTheFeaturesCardSaysWhyASwitchOnCantWork(t *testing.T) {
	h := newHost(t)
	h.setUpSMTP()
	if f := h.owner.features()["password-reset"]; len(f.Notes) != 0 {
		t.Errorf("with SMTP: notes = %q, want none", f.Notes)
	}
	h = newHostWith(t, func(o *server.Options) { o.PublicURL = "" })
	h.setUpSMTP()
	if f := h.owner.features()["password-reset"]; !slices.Equal(f.Notes, []string{"On, but ACOUSTIC_BOT_PUBLIC_URL isn't set."}) {
		t.Errorf("without a public URL: notes = %q", f.Notes)
	}
	// Off, nothing keeps it from working.
	h.owner.setFeature("password-reset", false)
	h.setUpSMTP()
	if f := h.owner.features()["password-reset"]; len(f.Notes) != 0 {
		t.Errorf("off: notes = %q, want none", f.Notes)
	}
}

func TestAForcedSwitchCantBeChanged(t *testing.T) {
	h := newHostWith(t, func(o *server.Options) {
		o.Features = feature.Overrides{feature.PasswordReset: feature.ForcedOff}
	})
	f := h.owner.features()["password-reset"]
	if f.On || !f.Forced || !f.Saved || !slices.Equal(f.Notes, []string{"Set by ACOUSTIC_BOT_PASSWORD_RESET_ENABLED on this Host."}) {
		t.Errorf("forced off: %+v, want off, forced, saved on, and the variable named", f)
	}
	r := h.owner.setFeature("password-reset", true)
	if r.code != http.StatusConflict || !strings.Contains(r.msg, "Set by ACOUSTIC_BOT_PASSWORD_RESET_ENABLED on this Host.") {
		t.Errorf("change a forced switch: status = %d, body %s, want 409 with the variable", r.code, r.msg)
	}
	for _, l := range h.activityLines() {
		if strings.Contains(l, "feature.") {
			t.Errorf("activity log has %q, want nothing for a forced switch", l)
		}
	}
}

func TestWithPasswordResetByEmailOffNobodyAsksForOneAndSentLinksWaitForItToComeBack(t *testing.T) {
	h := newHost(t)
	h.setUpSMTP()
	bob, bobUser := h.addUser("bob")
	h.confirmEmail(bob, "bob@example.org")
	if !passwordResetByEmail(t, newClient(t, h.h)) {
		t.Error("about: password reset by email isn't offered on a Host with SMTP")
	}
	emailed := h.emailedResetLink()

	if r := h.owner.setFeature("password-reset", false); r.code != http.StatusOK {
		t.Fatalf("turn off: status = %d, body %s", r.code, r.msg)
	}
	if passwordResetByEmail(t, newClient(t, h.h)) {
		t.Error("about: password reset by email is offered while off")
	}
	if !emailEnabled(t, newClient(t, h.h)) {
		t.Error("about: email (invites, addresses) went with password reset")
	}
	const reason = "An Owner turned off password reset by email in Host settings."
	for name, c := range map[string]*client{"signed out": newClient(t, h.h), "the Owner": h.owner} {
		res := c.do(http.MethodPost, "/api/v1/password-reset/email", `{"login":"bob"}`)
		if res.Code != http.StatusConflict || decode(t, res)["error"] != reason {
			t.Errorf("%s asks while off: status = %d, body %s, want 409 with the reason", name, res.Code, res.Body)
		}
	}
	// The switch comes before reading the request.
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset/email", `not JSON`); res.Code != http.StatusConflict {
		t.Errorf("a malformed request while off: status = %d, want 409", res.Code)
	}
	res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset", newPassword(emailed, "new horse battery"))
	if res.Code != http.StatusConflict || decode(t, res)["error"] != reason {
		t.Errorf("an emailed link while off: status = %d, body %s, want 409 with the reason", res.Code, res.Body)
	}

	// A link a User manager issues still lets bob back in. It replaces
	// the emailed one.
	issued := decodeAs[resetLinkBody](t, h.owner.do(http.MethodPost, resetPath(bobUser.ID), ""))
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset", newPassword(issued.Token, "issued horse battery")); res.Code != http.StatusOK {
		t.Errorf("an issued link while off: status = %d, body %s", res.Code, res.Body)
	}

	// Switched back on before it expires, an emailed link works again.
	if r := h.owner.setFeature("password-reset", true); r.code != http.StatusOK {
		t.Fatalf("turn on: status = %d", r.code)
	}
	emailed = h.emailedResetLink()
	if r := h.owner.setFeature("password-reset", false); r.code != http.StatusOK {
		t.Fatalf("turn off: status = %d", r.code)
	}
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset", newPassword(emailed, "new horse battery")); res.Code != http.StatusConflict {
		t.Errorf("an emailed link while off: status = %d, want 409", res.Code)
	}
	if r := h.owner.setFeature("password-reset", true); r.code != http.StatusOK {
		t.Fatalf("turn on: status = %d", r.code)
	}
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset", newPassword(emailed, "new horse battery")); res.Code != http.StatusOK {
		t.Errorf("the same link once on again: status = %d, body %s", res.Code, res.Body)
	}
	if !h.signsIn("bob", "new horse battery") {
		t.Error("the new password doesn't work")
	}
}

// emailedResetLink has bob ask for a reset link by email, and returns
// its token.
func (h *host) emailedResetLink() string {
	h.t.Helper()
	if res := newClient(h.t, h.h).do(http.MethodPost, "/api/v1/password-reset/email", `{"login":"bob"}`); res.Code != http.StatusAccepted {
		h.t.Fatalf("reset by email: status = %d, body %s", res.Code, res.Body)
	}
	sent := h.mailbox().to("bob@example.org")
	return linkToken(h.t, sent[len(sent)-1].Body, "/reset-password")
}

func TestPasswordResetByEmailForcedOffStaysOffWhateverIsSaved(t *testing.T) {
	h := newHostWith(t, func(o *server.Options) {
		o.Features = feature.Overrides{feature.PasswordReset: feature.ForcedOff}
	})
	h.setUpSMTP()
	if passwordResetByEmail(t, newClient(t, h.h)) {
		t.Error("about: offered while forced off")
	}
	const reason = "ACOUSTIC_BOT_PASSWORD_RESET_ENABLED turns off password reset by email on this Host."
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset/email", `{"login":"bob"}`); res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), reason) {
		t.Errorf("forced off: status = %d, body %s, want 409 with %q", res.Code, res.Body, reason)
	}
	want := switchBody{Name: "password reset by email", Reason: reason, Forced: true}
	if got := aboutSwitches(t, h.owner)["password-reset"]; got != want {
		t.Errorf("about: password reset = %+v, want %+v", got, want)
	}
}

func passwordResetByEmail(t *testing.T, c *client) bool {
	t.Helper()
	return decode(t, c.do(http.MethodGet, "/api/v1/about", ""))["passwordResetByEmail"] == true
}

func TestTheWebUIIsToldWhichFeaturesAreOn(t *testing.T) {
	h := newHost(t)
	states := func() map[string]switchBody { return aboutSwitches(t, h.owner) }
	if got := states(); !got["downloads"].On || !got["password-reset"].On {
		t.Errorf("fresh Host: features = %v, want all on", got)
	}
	h.owner.setFeature("downloads", false)
	want := switchBody{Name: "downloading links", Reason: "An Owner turned off downloading links in Host settings."}
	if got := states(); got["downloads"] != want || !got["password-reset"].On {
		t.Errorf("downloading off: features = %v, want downloads %+v", got, want)
	}
}
