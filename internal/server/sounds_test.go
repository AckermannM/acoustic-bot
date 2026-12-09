package server_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/server"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// soundBody is a Sound as GET /api/v1/sounds lists it.
type soundBody struct {
	ID         int64        `json:"id"`
	Name       string       `json:"name"`
	DurationMs int64        `json:"durationMs"`
	Volume     *int         `json:"volume"`
	AddedBy    *userRefBody `json:"addedBy"`
}

// importSounds has the Owner import SinusBot SFX Tracks as Sounds.
func (h *host) importSounds(sounds ...store.SinusBotSound) {
	h.t.Helper()
	owner, err := h.db.UserByUsername(h.t.Context(), "alice")
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.db.ImportSinusBot(h.t.Context(), store.SinusBotImport{Owner: owner.ID, Sounds: sounds, Now: time.Now()}); err != nil {
		h.t.Fatal(err)
	}
}

// sounds lists the Sounds as c.
func (c *client) sounds() []soundBody {
	c.t.Helper()
	res := c.do(http.MethodGet, "/api/v1/sounds", "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("GET /sounds: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[[]soundBody](c.t, res)
}

const (
	airhornBlob = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rimshotBlob = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func TestImportedSoundsAreListedByNameWithTheirVolume(t *testing.T) {
	h := newHost(t)
	h.importSounds(
		store.SinusBotSound{ID: "2", Name: "rimshot", Blob: rimshotBlob, Duration: 1500 * time.Millisecond},
		store.SinusBotSound{ID: "1", Name: "Airhorn", Blob: airhornBlob, Duration: 2 * time.Second, Volume: 80},
	)

	got := h.owner.sounds()
	if len(got) != 2 {
		t.Fatalf("Sounds = %+v, want two", got)
	}
	air, rim := got[0], got[1]
	if air.Name != "Airhorn" || air.DurationMs != 2000 || air.Volume == nil || *air.Volume != 80 ||
		air.AddedBy == nil || air.AddedBy.Username != "alice" {
		t.Errorf("first Sound = %+v, want the Airhorn, 2 s, at 80 %%, added by alice", air)
	}
	if rim.Name != "rimshot" || rim.DurationMs != 1500 || rim.Volume != nil {
		t.Errorf("second Sound = %+v, want the rimshot, 1.5 s, at the default volume (null)", rim)
	}
}

func TestPlayASoundOnAnyInstanceOrManageSoundsListsSounds(t *testing.T) {
	h := newHost(t)
	lounge := h.create(loungeJSON)
	h.importSounds(store.SinusBotSound{ID: "1", Name: "Airhorn", Blob: airhornBlob, Duration: time.Second})

	player, pu := h.addUser("pat")
	g := toUser(h.role("Listener"), pu)
	g["instanceId"] = lounge.ID
	h.grant(g)
	if got := player.sounds(); len(got) != 1 {
		t.Errorf("play a Sound on the Lounge only: Sounds = %+v, want the Airhorn", got)
	}

	curator, cu := h.addUser("cy")
	manage := h.owner.do(http.MethodPost, "/api/v1/roles", `{"name":"Sound keeper","permissions":["sounds.manage"]}`)
	if manage.Code != http.StatusCreated {
		t.Fatalf("create Role: status = %d, body %s", manage.Code, manage.Body)
	}
	h.grant(toUser(decodeAs[roleBody](t, manage), cu))
	if got := curator.sounds(); len(got) != 1 {
		t.Errorf("manage Sounds: Sounds = %+v, want the Airhorn", got)
	}

	stranger, _ := h.addUser("sam")
	if res := stranger.do(http.MethodGet, "/api/v1/sounds", ""); res.Code != http.StatusForbidden {
		t.Errorf("neither Permission: status = %d, want 403", res.Code)
	}
}

func TestAChangeToTheSoundsReachesThoseWhoMayListThem(t *testing.T) {
	h := newHost(t)
	lounge := h.create(loungeJSON)
	player, pu := h.addUser("pat")
	g := toUser(h.role("Listener"), pu)
	g["instanceId"] = lounge.ID
	h.grant(g)
	stranger, _ := h.addUser("sam")
	playerEvents := h.events(player)
	strangerEvents := h.events(stranger)

	h.importSounds(store.SinusBotSound{ID: "1", Name: "Airhorn", Blob: airhornBlob, Duration: time.Second})
	if e := playerEvents.next(); e.Type != "sounds" {
		t.Errorf("play a Sound on the Lounge: next event = %+v, want sounds", e)
	}
	// An Instance change after it is the next thing the stranger hears,
	// since the Sound change before it was kept from them.
	h.create(`{"name":"Other","nickname":"Other Bot","serverAddress":"ts.example.org"}`)
	if e := strangerEvents.next(); e.Type != "instance" {
		t.Errorf("neither Permission: next event = %+v, want only the Instance change after it", e)
	}
}

func TestWithTheSoundboardOffSoundsAreRefusedButKept(t *testing.T) {
	h := newHost(t)
	h.importSounds(store.SinusBotSound{ID: "1", Name: "Airhorn", Blob: airhornBlob, Duration: time.Second})
	stranger, _ := h.addUser("sam")
	if r := h.owner.setFeature("soundboard", false); r.code != http.StatusOK {
		t.Fatalf("turn the soundboard off: status = %d, body %s", r.code, r.msg)
	}

	const reason = "An Owner turned off the soundboard in Host settings."
	for who, c := range map[string]*client{"the Owner": h.owner, "a User with neither Permission": stranger} {
		res := c.do(http.MethodGet, "/api/v1/sounds", "")
		if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), reason) {
			t.Errorf("%s lists Sounds: status = %d, body %s; want 409 with the reason", who, res.Code, res.Body)
		}
	}
	// The importer brings SFX Tracks in as Sounds while it is off.
	h.importSounds(store.SinusBotSound{ID: "2", Name: "Rimshot", Blob: rimshotBlob, Duration: time.Second})

	h.owner.setFeature("soundboard", true)
	if got := h.owner.sounds(); len(got) != 2 {
		t.Errorf("on again: Sounds = %+v, want the Airhorn and the Rimshot", got)
	}
}

func TestTheSoundboardForcedByItsVariableIsLocked(t *testing.T) {
	h := newHostWith(t, func(o *server.Options) {
		o.Features = feature.Overrides{feature.Soundboard: feature.ForcedOn}
	})
	f := h.owner.features()["soundboard"]
	if !f.On || !f.Forced || f.Name != "the soundboard" ||
		!slices.Equal(f.Notes, []string{"Set by ACOUSTIC_BOT_SOUNDBOARD_ENABLED on this Host."}) {
		t.Errorf("forced on: %+v, want on, forced, and the variable named", f)
	}
	if r := h.owner.setFeature("soundboard", false); r.code != http.StatusConflict {
		t.Errorf("turn a forced soundboard off: status = %d, want 409", r.code)
	}
	// It needs no setup, so it is no Host problem.
	res := h.owner.do(http.MethodGet, "/api/v1/settings/problems", "")
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "soundboard") {
		t.Errorf("problems: status = %d, body %s; want none for the soundboard", res.Code, res.Body)
	}
}
