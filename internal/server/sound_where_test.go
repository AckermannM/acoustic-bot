package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// Instances of the sound Host by where they sit on the fake Voice server,
// each on its own server address so they connect at once.
const (
	inMusicJSON  = `{"name":"Music","nickname":"Music Bot","serverAddress":"ts1.example.org","channel":"Music"}`
	inMusic2JSON = `{"name":"Music 2","nickname":"Music Bot 2","serverAddress":"ts2.example.org","channel":"Music"}`
	inLoungeJSON = `{"name":"Lounge","nickname":"Lounge Bot","serverAddress":"ts3.example.org","channel":"Music/Lounge"}`
)

// notWhereIAm is the refusal of a "where I am" request that finds no
// Instance.
const notWhereIAm = "You aren't in a channel with an Instance you may use."

// linkAndJoin links each uid to the User and puts a client with it on
// the Voice server, in the channel with that ID.
func (h *soundHost) linkAndJoin(u userBody, uidChannels map[string]string) {
	h.t.Helper()
	for uid, channel := range uidChannels {
		res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/users/%d/voice-identities", u.ID), fmt.Sprintf(`{"uid":%q}`, uid))
		if res.Code != http.StatusCreated {
			h.t.Fatalf("link %s: status = %d, body %s", uid, res.Code, res.Body)
		}
		h.platform.Join(voice.Client{ID: "client-" + uid, UID: uid, Nickname: uid, ChannelID: channel})
	}
}

// playWhereIAm asks c to play the Sound where they are.
func playWhereIAm(c *client, sound int64) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", sound), `{"instance":null}`)
}

// mustPlayOn checks that res played the Sound on the Instance with that ID.
func (h *soundHost) mustPlayOn(res *httptest.ResponseRecorder, id int64, sound string) {
	h.t.Helper()
	if res.Code != http.StatusOK {
		h.t.Fatalf("play where I am: status = %d, body %s; want 200", res.Code, res.Body)
	}
	if in := decodeInstance(h.t, res); in.ID != id {
		h.t.Errorf("played on Instance %d, want %d", in.ID, id)
	}
	h.waitSound(id, sound)
}

// mustRefuseWhereIAm checks that res is the 409 and that none of the
// Instances plays a Sound.
func (h *soundHost) mustRefuseWhereIAm(res *httptest.ResponseRecorder, ids ...int64) {
	h.t.Helper()
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), notWhereIAm) {
		h.t.Errorf("status = %d, body %s; want 409 %q", res.Code, res.Body, notWhereIAm)
	}
	for _, id := range ids {
		if s := h.get(id).Status.Sound; s != nil {
			h.t.Errorf("Instance %d plays %+v, want no Sound", id, s)
		}
	}
}

func TestASoundPlaysOnTheInstanceInMyChannel(t *testing.T) {
	h := newSoundHost(t)
	music := h.connected(inMusicJSON)
	lounge := h.connected(inLoungeJSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	h.linkAndJoin(pu, map[string]string{"uid-pat": "3"})

	h.mustPlayOn(playWhereIAm(pat, h.rimshot), lounge.ID, "Rimshot")
	if s := h.get(music.ID).Status.Sound; s != nil {
		t.Errorf("the Music Instance plays %+v, want no Sound", s)
	}

	// No instance at all is "where I am" too, and so is stopping.
	res := pat.do(http.MethodPost, "/api/v1/sounds/stop", `{}`)
	if res.Code != http.StatusOK || decodeInstance(t, res).ID != lounge.ID {
		t.Fatalf("stop where I am: status = %d; want 200 naming the Lounge", res.Code)
	}
	h.waitSound(lounge.ID, "")
	h.clock.add(time.Minute) // past the cooldown between Sounds
	h.mustPlayOn(pat.do(http.MethodPost, fmt.Sprintf("/api/v1/sounds/%d/play", h.rimshot), `{}`), lounge.ID, "Rimshot")
}

func TestWhereIAmNeedsAnInstanceInMyChannel(t *testing.T) {
	h := newSoundHost(t)
	music := h.connected(inMusicJSON)
	h.platform.Join(voice.Client{ID: "unlinked", UID: "uid-unlinked", ChannelID: "2"})
	elsewhere, eu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), eu))
	h.linkAndJoin(eu, map[string]string{"uid-pat": "1"})
	offline, ou := h.addUser("olga")
	h.grant(toUser(h.role("Listener"), ou))
	if res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/users/%d/voice-identities", ou.ID), `{"uid":"uid-olga"}`); res.Code != http.StatusCreated {
		t.Fatalf("link uid-olga: status = %d", res.Code)
	}

	for who, c := range map[string]*client{
		"in a channel without an Instance": elsewhere,
		"linked but not on the server":     offline,
		"with no linked Voice identity":    h.owner,
	} {
		t.Run(who, func(t *testing.T) {
			h.mustRefuseWhereIAm(playWhereIAm(c, h.rimshot), music.ID)
			if res := c.do(http.MethodPost, "/api/v1/sounds/stop", `{"instance":null}`); res.Code != http.StatusConflict {
				t.Errorf("stop: status = %d, want 409", res.Code)
			}
		})
	}
}

func TestTwoInstancesInMyChannelTheLowerIDPlays(t *testing.T) {
	h := newSoundHost(t)
	first := h.connected(inMusicJSON)
	second := h.connected(inMusic2JSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	h.linkAndJoin(pu, map[string]string{"uid-pat": "2"})

	h.mustPlayOn(playWhereIAm(pat, h.rimshot), first.ID, "Rimshot")
	if s := h.get(second.ID).Status.Sound; s != nil {
		t.Errorf("the second Instance plays %+v, want no Sound", s)
	}
}

func TestWhereIAmSkipsInstancesWhereICantPlayASound(t *testing.T) {
	h := newSoundHost(t)
	first := h.connected(inMusicJSON)
	second := h.connected(inMusic2JSON)
	lounge := h.connected(inLoungeJSON)
	pat, pu := h.addUser("pat")
	g := toUser(h.role("Listener"), pu)
	g["instanceId"] = second.ID
	h.grant(g)
	h.linkAndJoin(pu, map[string]string{"uid-pat": "2"})

	h.mustPlayOn(playWhereIAm(pat, h.rimshot), second.ID, "Rimshot")
	if s := h.get(first.ID).Status.Sound; s != nil {
		t.Errorf("the first Instance plays %+v, want it skipped", s)
	}
	h.rim.endLatest()
	h.waitSound(second.ID, "")

	h.platform.MoveClient("client-uid-pat", "3")
	h.mustRefuseWhereIAm(playWhereIAm(pat, h.rimshot), first.ID, second.ID, lounge.ID)
}

func TestEitherOfMyVoiceIdentitiesFindsWhereIAm(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(inLoungeJSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	h.linkAndJoin(pu, map[string]string{"uid-pat-desk": "1", "uid-pat-laptop": "3"})

	h.mustPlayOn(playWhereIAm(pat, h.rimshot), lounge.ID, "Rimshot")
}
