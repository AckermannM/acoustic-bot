package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

type linkCodeBody struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type voiceIdentityBody struct {
	ID           int64  `json:"id"`
	Platform     string `json:"platform"`
	Installation string `json:"installation"`
	UID          string `json:"uid"`
}

func (c *client) voiceIdentities() []voiceIdentityBody {
	c.t.Helper()
	res := c.do(http.MethodGet, "/api/v1/session/voice-identities", "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("GET own Voice identities: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[[]voiceIdentityBody](c.t, res)
}

func TestAUserLinksAVoiceIdentityWithACodeAndCanUnlinkIt(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")

	res := bob.do(http.MethodPost, "/api/v1/session/link-code", "")
	if res.Code != http.StatusCreated {
		t.Fatalf("link code: status = %d, body %s", res.Code, res.Body)
	}
	code := decodeAs[linkCodeBody](t, res)
	if code.Code == "" || !code.ExpiresAt.After(time.Now()) {
		t.Fatalf("link code = %+v", code)
	}
	// What the bot does when bob sends !link <code> in chat.
	if u, err := h.db.RedeemLinkCode(t.Context(), code.Code, voice.TeamSpeak3.IdentityKey("", "uid-bob="), time.Now()); err != nil || u.ID != bobUser.ID {
		t.Fatalf("redeem = %+v, %v; want bob", u, err)
	}

	ids := bob.voiceIdentities()
	if len(ids) != 1 || ids[0].UID != "uid-bob=" {
		t.Fatalf("bob's Voice identities = %+v, want uid-bob=", ids)
	}
	if got := h.owner.voiceIdentities(); len(got) != 0 {
		t.Errorf("the Owner's Voice identities = %+v, want none", got)
	}
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/session/voice-identities/%d", ids[0].ID), ""); res.Code != http.StatusNotFound {
		t.Errorf("the Owner unlinks bob's identity as their own: status = %d, want 404", res.Code)
	}
	if res := bob.do(http.MethodDelete, fmt.Sprintf("/api/v1/session/voice-identities/%d", ids[0].ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("unlink: status = %d", res.Code)
	}
	if got := bob.voiceIdentities(); len(got) != 0 {
		t.Errorf("after unlink: %+v, want none", got)
	}
}

func TestAUserManagerSetsLinksByHand(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	links := fmt.Sprintf("/api/v1/users/%d/voice-identities", bobUser.ID)

	if res := bob.do(http.MethodPost, links, `{"uid":"uid-bob="}`); res.Code != http.StatusForbidden {
		t.Errorf("bob without manage Users: status = %d, want 403", res.Code)
	}
	res := h.owner.do(http.MethodPost, links, `{"uid":" uid-bob= "}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("link by hand: status = %d, body %s", res.Code, res.Body)
	}
	vi := decodeAs[voiceIdentityBody](t, res)
	if vi.UID != "uid-bob=" {
		t.Errorf("linked %+v, want uid-bob= trimmed", vi)
	}
	if res := h.owner.do(http.MethodPost, "/api/v1/users/1/voice-identities", `{"uid":"uid-bob="}`); res.Code != http.StatusConflict {
		t.Errorf("bob's identity for the Owner: status = %d, want 409", res.Code)
	}
	if res := h.owner.do(http.MethodPost, links, `{"uid":""}`); res.Code != http.StatusBadRequest {
		t.Errorf("an empty UID: status = %d, want 400", res.Code)
	}
	if res := h.owner.do(http.MethodPost, "/api/v1/users/999/voice-identities", `{"uid":"uid-x="}`); res.Code != http.StatusNotFound {
		t.Errorf("an unknown User: status = %d, want 404", res.Code)
	}

	list := h.owner.do(http.MethodGet, "/api/v1/users", "")
	if !strings.Contains(list.Body.String(), `"uid-bob="`) {
		t.Errorf("Users list = %s, want bob's Voice identity in it", list.Body)
	}

	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("%s/%d", links, vi.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("unlink by hand: status = %d", res.Code)
	}
	if got := bob.voiceIdentities(); len(got) != 0 {
		t.Errorf("after unlink: %+v, want none", got)
	}
}

func TestVoiceIdentitiesNameTheirPlatformAndInstallation(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	links := fmt.Sprintf("/api/v1/users/%d/voice-identities", bobUser.ID)
	for _, body := range []string{
		`{"uid":"501"}`,
		`{"platform":"fluxer","installation":" Fluxer.example.org:443/ ","uid":"501"}`,
		`{"platform":"fluxer","installation":"https://fluxer.example.com","uid":"501"}`,
	} {
		if res := h.owner.do(http.MethodPost, links, body); res.Code != http.StatusCreated {
			t.Fatalf("link %s: status = %d, body %s", body, res.Code, res.Body)
		}
	}

	got := bob.voiceIdentities()
	for i := range got {
		got[i].ID = 0
	}
	want := []voiceIdentityBody{
		{Platform: "teamspeak3", UID: "501"},
		{Platform: "fluxer", Installation: "https://fluxer.example.org", UID: "501"},
		{Platform: "fluxer", Installation: "https://fluxer.example.com", UID: "501"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("bob's Voice identities = %+v, want %+v", got, want)
	}

	for name, body := range map[string]string{
		"an unknown platform":           `{"platform":"mumble","uid":"501"}`,
		"no installation":               `{"platform":"fluxer","uid":"501"}`,
		"what is no installation":       `{"platform":"fluxer","installation":"https://x.example.org/app","uid":"501"}`,
		"a name for a user ID":          `{"platform":"fluxer","installation":"fluxer.example.org","uid":"bob"}`,
		"an installation for TeamSpeak": `{"installation":"fluxer.example.org","uid":"501"}`,
	} {
		if res := h.owner.do(http.MethodPost, links, body); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, res.Code)
		}
	}
	// The same account, its installation written differently, is taken.
	if res := h.owner.do(http.MethodPost, "/api/v1/users/1/voice-identities",
		`{"platform":"fluxer","installation":"HTTPS://FLUXER.example.org","uid":"501"}`); res.Code != http.StatusConflict {
		t.Errorf("bob's account for the Owner: status = %d, want 409", res.Code)
	}
}

func TestTheCommandPrefixIsAnInstanceSettingDefaultingToBang(t *testing.T) {
	h := newHost(t)

	in := h.create(loungeJSON)
	if in.CommandPrefix != "!" {
		t.Errorf("new Instance's prefix = %q, want !", in.CommandPrefix)
	}
	res := h.owner.do(http.MethodPatch, fmt.Sprintf("/api/v1/instances/%d", in.ID), `{"commandPrefix":"."}`)
	if res.Code != http.StatusOK {
		t.Fatalf("edit: status = %d, body %s", res.Code, res.Body)
	}
	if got := h.get(in.ID).CommandPrefix; got != "." {
		t.Errorf("prefix = %q, want .", got)
	}
	for _, bad := range []string{`""`, `"! "`, `"toolong!!"`} {
		res := h.owner.do(http.MethodPatch, fmt.Sprintf("/api/v1/instances/%d", in.ID), `{"commandPrefix":`+bad+`}`)
		if res.Code != http.StatusBadRequest {
			t.Errorf("prefix %s: status = %d, want 400", bad, res.Code)
		}
	}
}
