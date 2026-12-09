package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// testClock is a Host's time, which moves only when a test moves it.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

// Now is the clock's time, a server.Options.Now.
func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// add moves the clock on by d.
func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestASecondSoundWithinTheCooldownIsRefusedWithTheWait(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.joinAs(h.owner, lounge)

	if code := playSound(h.owner, h.rimshot, lounge.ID); code != http.StatusOK {
		t.Fatalf("first play: status = %d, want 200", code)
	}
	h.waitSound(lounge.ID, "Rimshot")

	h.clock.add(time.Second)
	res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.airhorn), fmt.Sprintf(`{"instance":%d}`, lounge.ID))
	if res.Code != http.StatusTooManyRequests {
		t.Fatalf("play 1 s later: status = %d, body %s; want 429", res.Code, res.Body)
	}
	if got := res.Header().Get("Retry-After"); got != "2" {
		t.Errorf("Retry-After = %q, want 2", got)
	}
	if !strings.Contains(res.Body.String(), "2 s") {
		t.Errorf("body %s, want it to name the 2 s left", res.Body)
	}
	if s := h.get(lounge.ID).Status.Sound; s == nil || s.Name != "Rimshot" {
		t.Errorf("after the refusal: Sound %+v, want the Rimshot playing on", s)
	}

	h.clock.add(2 * time.Second)
	if code := playSound(h.owner, h.airhorn, lounge.ID); code != http.StatusOK {
		t.Errorf("play once the cooldown is over: status = %d, want 200", code)
	}
}

func TestTheCooldownSpansInstances(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.joinAs(h.owner, lounge)
	other := h.connected(`{"name":"Other","nickname":"Other Bot","serverAddress":"ts2.example.org"}`)
	h.joinAs(h.owner, other)

	if code := playSound(h.owner, h.rimshot, lounge.ID); code != http.StatusOK {
		t.Fatalf("play on the Lounge: status = %d, want 200", code)
	}
	if code := playSound(h.owner, h.rimshot, other.ID); code != http.StatusTooManyRequests {
		t.Errorf("play on the Other right after: status = %d, want 429", code)
	}
	if s := h.get(other.ID).Status.Sound; s != nil {
		t.Errorf("the Other plays %+v, want no Sound", s)
	}
}

func TestOneUsersCooldownNeverBlocksAnothers(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.joinAs(h.owner, lounge)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	h.joinAs(pat, lounge)

	if code := playSound(h.owner, h.rimshot, lounge.ID); code != http.StatusOK {
		t.Fatalf("the Owner's play: status = %d, want 200", code)
	}
	if code := playSound(pat, h.rimshot, lounge.ID); code != http.StatusOK {
		t.Errorf("pat's play right after: status = %d, want 200", code)
	}
	if code := playSound(pat, h.rimshot, lounge.ID); code != http.StatusTooManyRequests {
		t.Errorf("pat's second play: status = %d, want 429", code)
	}
}

func TestStopIsNeverRefusedByTheCooldown(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.joinAs(h.owner, lounge)

	playSound(h.owner, h.rimshot, lounge.ID)
	h.waitSound(lounge.ID, "Rimshot")
	if code := stopSound(h.owner, lounge.ID); code != http.StatusOK {
		t.Errorf("stop right after playing: status = %d, want 200", code)
	}
	h.waitSound(lounge.ID, "")
	if code := stopSound(h.owner, lounge.ID); code != http.StatusOK {
		t.Errorf("stop again: status = %d, want 200", code)
	}
}

func TestAPlayThatFailsStartsNoCooldown(t *testing.T) {
	h := newSoundHost(t)
	idle := h.create(loungeJSON)

	if code := playSound(h.owner, h.rimshot, idle.ID); code != http.StatusConflict {
		t.Fatalf("play on a disconnected Instance: status = %d, want 409", code)
	}
	h.mustDo(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/connect", idle.ID), "")
	h.waitFor(idle.ID, "connected")
	h.joinAs(h.owner, idle)
	if code := playSound(h.owner, h.rimshot, idle.ID); code != http.StatusOK {
		t.Errorf("play once connected: status = %d, want 200", code)
	}
}

func TestAChangedCooldownAppliesToTheNextPlay(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.joinAs(h.owner, lounge)

	res := h.owner.do(http.MethodGet, "/api/v1/settings/soundboard", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"cooldownSeconds":3`) {
		t.Errorf("GET soundboard: status = %d, body %s; want the default 3 s cooldown", res.Code, res.Body)
	}
	for _, bad := range []string{`{"maxLengthSeconds":15,"cooldownSeconds":-1}`, `{"maxLengthSeconds":15,"cooldownSeconds":61}`} {
		if res := h.owner.do(http.MethodPut, "/api/v1/settings/soundboard", bad); res.Code != http.StatusBadRequest {
			t.Errorf("PUT %s: status = %d, want 400", bad, res.Code)
		}
	}

	playSound(h.owner, h.rimshot, lounge.ID)
	h.clock.add(5 * time.Second)
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/soundboard", `{"maxLengthSeconds":15,"cooldownSeconds":10}`); res.Code != http.StatusOK {
		t.Fatalf("PUT a 10 s cooldown: status = %d, body %s", res.Code, res.Body)
	}
	res = h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.rimshot), fmt.Sprintf(`{"instance":%d}`, lounge.ID))
	if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") != "5" {
		t.Errorf("play 5 s in under a 10 s cooldown: status = %d, Retry-After %q; want 429 and 5", res.Code, res.Header().Get("Retry-After"))
	}

	if res := h.owner.do(http.MethodPut, "/api/v1/settings/soundboard", `{"maxLengthSeconds":15,"cooldownSeconds":0}`); res.Code != http.StatusOK {
		t.Fatalf("PUT no cooldown: status = %d, body %s", res.Code, res.Body)
	}
	for i := range 2 {
		if code := playSound(h.owner, h.rimshot, lounge.ID); code != http.StatusOK {
			t.Errorf("play %d without a cooldown: status = %d, want 200", i+1, code)
		}
	}
}

func TestACompanionAppsPlayCountsTowardItsUsersCooldown(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.joinAs(h.owner, lounge)
	deck := h.app(h.owner.personalToken("Deck", []string{"sounds:play"}).Token)

	if code := playSound(deck, h.rimshot, lounge.ID); code != http.StatusOK {
		t.Fatalf("the app's play: status = %d, want 200", code)
	}
	if code := playSound(h.owner, h.rimshot, lounge.ID); code != http.StatusTooManyRequests {
		t.Errorf("the Owner's play in the web UI right after: status = %d, want 429", code)
	}
	if code := playSound(deck, h.rimshot, lounge.ID); code != http.StatusTooManyRequests {
		t.Errorf("the app's second play: status = %d, want 429", code)
	}
}
