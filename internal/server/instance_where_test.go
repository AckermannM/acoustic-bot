package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// whereIAmPath names the Instance "where I am", for apps that control
// playback there (a Stream Deck's Skip key, say).
const whereIAmPath = "/api/v1/instances/where-i-am"

// mustBeWhereIAm checks that c finds itself at the Instance with that ID.
func mustBeWhereIAm(t *testing.T, c *client, id int64) {
	t.Helper()
	res := c.do(http.MethodGet, whereIAmPath, "")
	if res.Code != http.StatusOK {
		t.Fatalf("where I am: status = %d, body %s; want 200", res.Code, res.Body)
	}
	if in := decodeInstance(t, res); in.ID != id {
		t.Errorf("where I am = Instance %d, want %d", in.ID, id)
	}
}

func TestWhereIAmNamesTheInstanceInMyChannel(t *testing.T) {
	h := newSoundHost(t)
	h.connected(inMusicJSON)
	lounge := h.connected(inLoungeJSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	h.linkAndJoin(pu, map[string]string{"uid-pat": "3"})

	mustBeWhereIAm(t, pat, lounge.ID)

	h.platform.MoveClient("client-uid-pat", "1")
	res := pat.do(http.MethodGet, whereIAmPath, "")
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), notWhereIAm) {
		t.Errorf("in a channel without an Instance: status = %d, body %s; want 409 %q", res.Code, res.Body, notWhereIAm)
	}
}

func TestWhereIAmPicksTheLowerIDOfTwo(t *testing.T) {
	h := newSoundHost(t)
	first := h.connected(inMusicJSON)
	h.connected(inMusic2JSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	h.linkAndJoin(pu, map[string]string{"uid-pat": "2"})

	mustBeWhereIAm(t, pat, first.ID)
}

func TestWhereIAmForAnAppNeedsPlaybackReadAndKeepsToItsGrant(t *testing.T) {
	h := newSoundHost(t)
	h.connected(inMusicJSON)
	second := h.connected(inMusic2JSON)
	pat, pu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), pu))
	h.linkAndJoin(pu, map[string]string{"uid-pat": "2"})

	// The first has the lower ID, so pat's session would find that one.
	deck := h.app(pat.personalToken("Deck", []string{"playback:read"}, second.ID).Token)
	mustBeWhereIAm(t, deck, second.ID)

	board := h.app(pat.personalToken("Board", []string{"sounds:play"}).Token)
	if res := board.do(http.MethodGet, whereIAmPath, ""); res.Code != http.StatusForbidden {
		t.Errorf("sounds:play only: status = %d, want 403", res.Code)
	}
}
