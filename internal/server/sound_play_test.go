package server_test

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// soundHost is a Host whose Instances decode the Airhorn as a quarter of
// a second at level 1000, the Rimshot as audio that plays until the test
// ends it through rim, and everything else as a long tone. It has both
// Sounds, the Airhorn at its own volume of 50 %.
type soundHost struct {
	*host
	rim              *gates
	airhorn, rimshot int64
}

func newSoundHost(t *testing.T) *soundHost {
	t.Helper()
	rim := &gates{}
	h := newHostDecoding(t, func(path string, from time.Duration) (io.ReadCloser, error) {
		switch filepath.Base(path) {
		case airhornBlob:
			return audiotest.Tone(12, 1000), nil
		case rimshotBlob:
			return rim.decode(path, from)
		}
		return audiotest.Tone(5000, 1000), nil
	})
	h.importSounds(
		store.SinusBotSound{ID: "1", Name: "Airhorn", Blob: airhornBlob, Duration: 250 * time.Millisecond, Volume: 50},
		store.SinusBotSound{ID: "2", Name: "Rimshot", Blob: rimshotBlob, Duration: time.Second},
	)
	sh := &soundHost{host: h, rim: rim}
	for _, s := range h.owner.sounds() {
		switch s.Name {
		case "Airhorn":
			sh.airhorn = s.ID
		case "Rimshot":
			sh.rimshot = s.ID
		}
	}
	return sh
}

// connected creates an Instance from body and connects it.
func (h *soundHost) connected(body string) instanceBody {
	h.t.Helper()
	in := h.create(body)
	h.mustDo(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/connect", in.ID), "")
	return h.waitFor(in.ID, "connected")
}

// playSound asks c to play the Sound on the Instance and returns the
// status.
func playSound(c *client, sound, instance int64) int {
	c.t.Helper()
	return c.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", sound), fmt.Sprintf(`{"instance":%d}`, instance)).Code
}

// stopSound asks c to stop the Sound that plays on the Instance and
// returns the status.
func stopSound(c *client, instance int64) int {
	c.t.Helper()
	return c.do(http.MethodPost, "/api/v1/sounds/stop", fmt.Sprintf(`{"instance":%d}`, instance)).Code
}

// waitSound polls the Instance until the Sound named want plays, or none
// for "".
func (h *soundHost) waitSound(id int64, want string) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s := h.get(id).Status.Sound
		if (s == nil && want == "") || (s != nil && s.Name == want) {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("Instance %d plays Sound %+v, want %q", id, s, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// levels are the levels of the audio frames the Instance's one live
// session received.
func (h *soundHost) levels() []int16 {
	h.t.Helper()
	live := h.platform.Live()
	if len(live) != 1 {
		h.t.Fatalf("%d live sessions, want one", len(live))
	}
	var out []int16
	for _, f := range live[0].Audio() {
		out = append(out, int16(binary.LittleEndian.Uint16(f.Data)))
	}
	return out
}

func TestAPlayedSoundShowsInTheStatusUntilItEnds(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)

	res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.rimshot), fmt.Sprintf(`{"instance":%d}`, lounge.ID))
	if res.Code != http.StatusOK {
		t.Fatalf("play: status = %d, body %s", res.Code, res.Body)
	}
	in := decodeInstance(t, res)
	if in.ID != lounge.ID || in.Status.Sound == nil || in.Status.Sound.ID != h.rimshot || in.Status.Sound.Name != "Rimshot" {
		t.Errorf("play answers %+v, want the Lounge playing the Rimshot", in)
	}
	h.waitSound(lounge.ID, "Rimshot")

	h.rim.endLatest()
	h.waitSound(lounge.ID, "")
}

func TestPlayASoundOnTheInstanceIsWhatPlayingASoundThereNeeds(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	other := h.connected(`{"name":"Other","nickname":"Other Bot","serverAddress":"ts2.example.org"}`)
	player, pu := h.addUser("pat")
	g := toUser(h.role("Listener"), pu)
	g["instanceId"] = lounge.ID
	h.grant(g)
	stranger, _ := h.addUser("sam")

	if code := playSound(stranger, h.rimshot, lounge.ID); code != http.StatusForbidden {
		t.Errorf("without play a Sound: status = %d, want 403", code)
	}
	if code := playSound(player, h.rimshot, lounge.ID); code != http.StatusOK {
		t.Errorf("play a Sound on the Lounge, there: status = %d, want 200", code)
	}
	h.waitSound(lounge.ID, "Rimshot")

	refusals := map[string]string{}
	for what, id := range map[string]int64{"on the Other": other.ID, "on an unknown Instance": 999} {
		res := player.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.rimshot), fmt.Sprintf(`{"instance":%d}`, id))
		if res.Code != http.StatusForbidden {
			t.Errorf("play a Sound on the Lounge only, %s: status = %d, want 403", what, res.Code)
		}
		refusals[what] = res.Body.String()
		if code := stopSound(player, id); code != http.StatusForbidden {
			t.Errorf("stop %s: status = %d, want 403", what, code)
		}
	}
	if refusals["on the Other"] != refusals["on an unknown Instance"] {
		t.Errorf("refusals differ: %q and %q; want the same", refusals["on the Other"], refusals["on an unknown Instance"])
	}
	if s := h.get(other.ID).Status.Sound; s != nil {
		t.Errorf("the Other plays %+v, want no Sound", s)
	}
}

func TestPlayingASoundNeedsAConnectedInstanceAndAPickedOne(t *testing.T) {
	h := newSoundHost(t)
	idle := h.create(loungeJSON)

	res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.rimshot), fmt.Sprintf(`{"instance":%d}`, idle.ID))
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "isn't connected") {
		t.Errorf("disconnected: status = %d, body %s; want 409 with the reason", res.Code, res.Body)
	}
	// "Where I am" isn't served yet.
	for _, body := range []string{`{"instance":null}`, `{}`} {
		if res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.rimshot), body); res.Code != http.StatusBadRequest {
			t.Errorf("play with %s: status = %d, want 400", body, res.Code)
		}
	}
	if code := playSound(h.owner, 999, idle.ID); code != http.StatusNotFound {
		t.Errorf("an unknown Sound: status = %d, want 404", code)
	}
}

func TestStopStopsASoundSomeoneElseStarted(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	player, pu := h.addUser("pat")
	g := toUser(h.role("Listener"), pu)
	g["instanceId"] = lounge.ID
	h.grant(g)

	playSound(h.owner, h.rimshot, lounge.ID)
	h.waitSound(lounge.ID, "Rimshot")
	res := player.do(http.MethodPost, "/api/v1/sounds/stop", fmt.Sprintf(`{"instance":%d}`, lounge.ID))
	if res.Code != http.StatusOK {
		t.Fatalf("stop: status = %d, body %s", res.Code, res.Body)
	}
	if in := decodeInstance(t, res); in.ID != lounge.ID || in.Status.Sound != nil {
		t.Errorf("stop answers %+v, want the Lounge playing no Sound", in)
	}
	// Stopping when nothing plays changes nothing.
	if code := stopSound(player, lounge.ID); code != http.StatusOK {
		t.Errorf("stop again: status = %d, want 200", code)
	}
}

func TestWithTheSoundboardOffNoSoundStartsButOnePlayingPlaysOut(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	playSound(h.owner, h.rimshot, lounge.ID)
	h.waitSound(lounge.ID, "Rimshot")

	if r := h.owner.setFeature("soundboard", false); r.code != http.StatusOK {
		t.Fatalf("turn the soundboard off: status = %d, body %s", r.code, r.msg)
	}
	const reason = "An Owner turned off the soundboard in Host settings."
	res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.airhorn), fmt.Sprintf(`{"instance":%d}`, lounge.ID))
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), reason) {
		t.Errorf("play while off: status = %d, body %s; want 409 with the reason", res.Code, res.Body)
	}
	if code := stopSound(h.owner, lounge.ID); code != http.StatusConflict {
		t.Errorf("stop while off: status = %d, want 409", code)
	}
	if s := h.get(lounge.ID).Status.Sound; s == nil || s.Name != "Rimshot" {
		t.Errorf("after switching off: Sound %+v, want the Rimshot playing on", s)
	}
	h.rim.endLatest()
	h.waitSound(lounge.ID, "")
}

// soundEvent is an "instance" event as the player bar reads it.
type soundEvent struct {
	Type     string `json:"type"`
	Instance *struct {
		ID     int64 `json:"id"`
		Status struct {
			Sound *struct {
				Name string `json:"name"`
			} `json:"sound"`
		} `json:"status"`
	} `json:"instance"`
}

// nextSound reads up to the next "instance" event for the Instance and
// returns the name of the Sound it plays, "" for none.
func (s *eventStream) nextSound(id int64) string {
	s.t.Helper()
	for {
		_, data, err := s.conn.Read(s.ctx)
		if err != nil {
			s.t.Fatal(err)
		}
		var e soundEvent
		if err := json.Unmarshal(data, &e); err != nil {
			s.t.Fatal(err)
		}
		if e.Type != "instance" || e.Instance == nil || e.Instance.ID != id {
			continue
		}
		if e.Instance.Status.Sound == nil {
			return ""
		}
		return e.Instance.Status.Sound.Name
	}
}

func TestASoundStartingAndEndingAreInstanceChanges(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	ev := h.events(h.owner)

	playSound(h.owner, h.rimshot, lounge.ID)
	if got := ev.nextSound(lounge.ID); got != "Rimshot" {
		t.Errorf("after play: Sound %q, want the Rimshot", got)
	}
	h.rim.endLatest()
	if got := ev.nextSound(lounge.ID); got != "" {
		t.Errorf("after its end: Sound %q, want none", got)
	}
	h.clock.add(time.Minute) // past the cooldown between Sounds
	playSound(h.owner, h.rimshot, lounge.ID)
	ev.nextSound(lounge.ID)
	stopSound(h.owner, lounge.ID)
	if got := ev.nextSound(lounge.ID); got != "" {
		t.Errorf("after stop: Sound %q, want none", got)
	}
}

func TestAnImportedSoundPlaysAtItsOwnVolume(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.mustDo(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/volume", lounge.ID), `{"volume":100}`)

	if code := playSound(h.owner, h.airhorn, lounge.ID); code != http.StatusOK {
		t.Fatalf("play: status = %d", code)
	}
	h.waitSound(lounge.ID, "")

	// The Airhorn's 1000 at its own 50 %, −25 dB: 56.
	got := h.levels()
	if len(got) == 0 || slices.ContainsFunc(got, func(l int16) bool { return l != 56 && l != 0 }) {
		t.Errorf("levels %v, want the Airhorn at 56 only", got)
	}
}
