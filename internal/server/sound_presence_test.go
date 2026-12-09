package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// mustBeIn is the refusal of a Sound played on an Instance whose channel
// holds none of the User's linked Voice identities.
const mustBeIn = "You must be in that Instance's channel to play a Sound there."

// joinAs links a new Voice identity to the User c signs in as and puts a
// client with it on the Voice server, in the channel of the connected
// Instance in. It returns the client's ID, for moving it or taking it off.
func (h *host) joinAs(c *client, in instanceBody) string {
	h.t.Helper()
	res := c.do(http.MethodGet, "/api/v1/session", "")
	if res.Code != http.StatusOK {
		h.t.Fatalf("GET /session: status = %d", res.Code)
	}
	u := decodeAs[struct {
		User struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
		} `json:"user"`
	}](h.t, res).User
	ch := h.get(in.ID).Status.Channel
	if ch == nil {
		h.t.Fatalf("Instance %d is in no channel", in.ID)
	}
	uid := fmt.Sprintf("uid-%s-%d", u.Username, in.ID)
	if res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/users/%d/voice-identities", u.ID), fmt.Sprintf(`{"uid":%q}`, uid)); res.Code != http.StatusCreated {
		h.t.Fatalf("link %s: status = %d, body %s", uid, res.Code, res.Body)
	}
	id := "client-" + uid
	// Wait for the Instance to see the client, so that an events stream
	// opened next doesn't hear of it.
	w := h.m.Watch()
	defer w.Close()
	h.platform.Join(voice.Client{ID: id, UID: uid, Nickname: u.Username, ChannelID: ch.ID})
	deadline := time.After(5 * time.Second)
	for !slices.Contains(w.Changed(), in.ID) {
		select {
		case <-w.C():
		case <-deadline:
			h.t.Fatalf("Instance %d never saw %s join", in.ID, uid)
		}
	}
	return id
}

// mustRefuseOutside checks that res is the 409 for playing a Sound on an
// Instance from outside its channel, and that the Instance plays none.
func (h *soundHost) mustRefuseOutside(res *httptest.ResponseRecorder, id int64) {
	h.t.Helper()
	got := mustRefuseWithCode(h.t, res, http.StatusConflict, "not-where-i-am")
	if !strings.Contains(got.Error, mustBeIn) {
		h.t.Errorf("error = %q, want %q", got.Error, mustBeIn)
	}
	if s := h.get(id).Status.Sound; s != nil {
		h.t.Errorf("Instance %d plays %+v, want no Sound", id, s)
	}
}

// playOn asks c to play the Sound on the Instance.
func playOn(c *client, sound, instance int64) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", sound), fmt.Sprintf(`{"instance":%d}`, instance))
}

func TestASoundPlaysOnANamedInstanceOnlyFromItsChannel(t *testing.T) {
	h := newSoundHost(t)
	music := h.connected(inMusicJSON)
	lounge := h.connected(inLoungeJSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	h.joinAs(pat, lounge)

	h.mustRefuseOutside(playOn(pat, h.rimshot, music.ID), music.ID)

	// The refusal started no cooldown: a Sound plays at once where pat is.
	if res := playOn(pat, h.rimshot, lounge.ID); res.Code != http.StatusOK {
		t.Fatalf("play on the Lounge: status = %d, body %s; want 200", res.Code, res.Body)
	}
	h.waitSound(lounge.ID, "Rimshot")
}

func TestAnOwnerOutsideTheChannelIsRefusedToo(t *testing.T) {
	h := newSoundHost(t)
	music := h.connected(inMusicJSON)
	lounge := h.connected(inLoungeJSON)
	h.joinAs(h.owner, lounge)

	h.mustRefuseOutside(playOn(h.owner, h.rimshot, music.ID), music.ID)
}

func TestAUserWithNoLinkedVoiceIdentityCantPlayASound(t *testing.T) {
	h := newSoundHost(t)
	music := h.connected(inMusicJSON)
	h.platform.Join(voice.Client{ID: "someone", UID: "uid-someone", ChannelID: "2"})

	h.mustRefuseOutside(playOn(h.owner, h.rimshot, music.ID), music.ID)
}

func TestStoppingASoundWorksFromOutsideTheChannel(t *testing.T) {
	h := newSoundHost(t)
	music := h.connected(inMusicJSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	client := h.joinAs(pat, music)
	if res := playOn(pat, h.rimshot, music.ID); res.Code != http.StatusOK {
		t.Fatalf("play: status = %d, body %s", res.Code, res.Body)
	}
	h.waitSound(music.ID, "Rimshot")

	h.platform.Leave(client)
	if code := stopSound(pat, music.ID); code != http.StatusOK {
		t.Fatalf("stop from outside: status = %d, want 200", code)
	}
	h.waitSound(music.ID, "")
}

func TestAPinnedTokenIsRefusedOutsideTheChannel(t *testing.T) {
	h := newSoundHost(t)
	music := h.connected(inMusicJSON)
	lounge := h.connected(inLoungeJSON)
	h.joinAs(h.owner, lounge)
	deck := h.app(h.owner.personalToken("Music deck", []string{"sounds:play"}, music.ID).Token)

	h.mustRefuseOutside(playOn(deck, h.rimshot, music.ID), music.ID)
}

// youAreHere is whether the caller is in the channel of the Instance the
// response shows.
func youAreHere(t *testing.T, res *httptest.ResponseRecorder) bool {
	t.Helper()
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[struct {
		YouAreHere bool `json:"youAreHere"`
	}](t, res).YouAreHere
}

// nextHere reads up to the next "instance" event for the Instance id and
// returns whether it says the User is in its channel.
func (s *eventStream) nextHere(id int64) bool {
	s.t.Helper()
	for {
		_, data, err := s.conn.Read(s.ctx)
		if err != nil {
			s.t.Fatal(err)
		}
		var e struct {
			Type     string `json:"type"`
			Instance *struct {
				ID         int64 `json:"id"`
				YouAreHere bool  `json:"youAreHere"`
			} `json:"instance"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			s.t.Fatal(err)
		}
		if e.Type == "instance" && e.Instance != nil && e.Instance.ID == id {
			return e.Instance.YouAreHere
		}
	}
}

func TestAnInstanceTellsEachUserWhetherTheyAreInItsChannel(t *testing.T) {
	h := newSoundHost(t)
	music := h.connected(inMusicJSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	path := fmt.Sprintf("/api/v1/instances/%d", music.ID)
	if youAreHere(t, pat.do(http.MethodGet, path, "")) {
		t.Error("before joining: youAreHere, want not")
	}

	ev := h.events(pat)
	client := h.joinAs(pat, music)
	if !ev.nextHere(music.ID) {
		t.Error("event after joining: not youAreHere, want it")
	}
	if !youAreHere(t, pat.do(http.MethodGet, path, "")) {
		t.Error("after joining: not youAreHere, want it")
	}
	if youAreHere(t, h.owner.do(http.MethodGet, path, "")) {
		t.Error("the Owner, elsewhere: youAreHere, want not")
	}

	h.platform.MoveClient(client, "3")
	if ev.nextHere(music.ID) {
		t.Error("event after leaving: youAreHere, want not")
	}
}
