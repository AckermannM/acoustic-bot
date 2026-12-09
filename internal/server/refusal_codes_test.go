package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// refusalBody is an error answer with its machine-readable code.
type refusalBody struct {
	Error   string `json:"error"`
	Code    string `json:"code"`
	Feature string `json:"feature"`
}

// mustRefuseWithCode checks that res is a refusal with status and code.
func mustRefuseWithCode(t *testing.T, res *httptest.ResponseRecorder, status int, code string) refusalBody {
	t.Helper()
	if res.Code != status {
		t.Fatalf("status = %d, body %s; want %d", res.Code, res.Body, status)
	}
	got := decodeAs[refusalBody](t, res)
	if got.Code != code || got.Error == "" {
		t.Errorf("body = %+v, want code %q next to a sentence", got, code)
	}
	return got
}

func TestNotWhereIAmIsRefusedWithItsCode(t *testing.T) {
	h := newSoundHost(t)
	h.connected(inMusicJSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	h.linkAndJoin(pu, map[string]string{"uid-pat": "1"})

	mustRefuseWithCode(t, pat.do(http.MethodGet, whereIAmPath, ""), http.StatusConflict, "not-where-i-am")
	mustRefuseWithCode(t, playWhereIAm(pat, h.rimshot), http.StatusConflict, "not-where-i-am")
}

func TestAnOfflineInstanceIsRefusedWithItsCode(t *testing.T) {
	h := newSoundHost(t)
	in := h.create(`{"name":"Offline","nickname":"Offline Bot","serverAddress":"ts9.example.org","channel":"Music"}`)

	mustRefuseWithCode(t, h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/pause", in.ID), ""), http.StatusConflict, "instance-offline")
	mustRefuseWithCode(t, h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.rimshot), fmt.Sprintf(`{"instance":%d}`, in.ID)), http.StatusConflict, "instance-offline")
}

func TestNothingPlayingIsRefusedWithItsCode(t *testing.T) {
	h := newSoundHost(t)
	in := h.connected(inMusicJSON)

	mustRefuseWithCode(t, h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/pause", in.ID), ""), http.StatusConflict, "nothing-playing")
	mustRefuseWithCode(t, h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/resume", in.ID), ""), http.StatusConflict, "nothing-paused")
}

func TestASwitchedOffFeatureIsRefusedWithItsCodeAndKey(t *testing.T) {
	h := newSoundHost(t)
	in := h.connected(inMusicJSON)
	deck := h.app(h.owner.personalToken("Deck", []string{"sounds:play"}).Token)

	if r := h.owner.setFeature("soundboard", false); r.code != http.StatusOK {
		t.Fatalf("turn the soundboard off: status = %d, body %s", r.code, r.msg)
	}
	got := mustRefuseWithCode(t, deck.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.rimshot), fmt.Sprintf(`{"instance":%d}`, in.ID)), http.StatusConflict, "feature-off")
	if got.Feature != "soundboard" {
		t.Errorf("feature = %q, want soundboard", got.Feature)
	}

	if r := h.owner.setFeature("companion-apps", false); r.code != http.StatusOK {
		t.Fatalf("turn Companion Apps off: status = %d, body %s", r.code, r.msg)
	}
	got = mustRefuseWithCode(t, deck.do(http.MethodGet, "/api/v1/instances", ""), http.StatusConflict, "feature-off")
	if got.Feature != "companion-apps" {
		t.Errorf("feature = %q, want companion-apps", got.Feature)
	}
}

func TestTheSoundCooldownIsRefusedWithItsCode(t *testing.T) {
	h := newSoundHost(t)
	in := h.connected(inMusicJSON)
	h.joinAs(h.owner, in)

	if code := playSound(h.owner, h.rimshot, in.ID); code != http.StatusOK {
		t.Fatalf("first play: status = %d, want 200", code)
	}
	h.clock.add(time.Second)
	mustRefuseWithCode(t, h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.airhorn), fmt.Sprintf(`{"instance":%d}`, in.ID)), http.StatusTooManyRequests, "sound-cooldown")
}
