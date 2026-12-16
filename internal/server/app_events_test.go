package server_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// appEvent is an event on /api/v1/events as a Companion App reads it.
type appEvent struct {
	Type      string `json:"type"`
	Instances []struct {
		ID int64 `json:"id"`
	} `json:"instances"`
	Instance *struct {
		ID     int64 `json:"id"`
		Status struct {
			Sound *struct {
				Name string `json:"name"`
			} `json:"sound"`
		} `json:"status"`
	} `json:"instance"`
	ID int64 `json:"id"`
}

// nextApp reads the next event of any type.
func (s *eventStream) nextApp() appEvent {
	s.t.Helper()
	_, data, err := s.conn.Read(s.ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	var e appEvent
	if err := json.Unmarshal(data, &e); err != nil {
		s.t.Fatal(err)
	}
	return e
}

// untilInstance reads up to the next "instance" event for the Instance
// id, failing on any event that names one of others, and returns the
// name of the Sound it plays, "" for none.
func (s *eventStream) untilInstance(id int64, others ...int64) string {
	s.t.Helper()
	for {
		e := s.nextApp()
		named := e.ID
		if e.Instance != nil {
			named = e.Instance.ID
		}
		if slices.Contains(others, named) {
			s.t.Fatalf("heard %+v of Instance %d", e, named)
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

// instanceIDs are the IDs of the Instances e lists.
func (e appEvent) instanceIDs() []int64 {
	out := make([]int64, 0, len(e.Instances))
	for _, in := range e.Instances {
		out = append(out, in.ID)
	}
	return out
}

func TestATokenHearsNowPlayingOnItsInstancesOnly(t *testing.T) {
	h := newSoundHost(t)
	a := h.connected(loungeJSON)
	b := h.connected(`{"name":"Other","nickname":"Other Bot","serverAddress":"ts2.example.org"}`)
	h.joinAs(h.owner, a)
	h.joinAs(h.owner, b)
	app := h.app(h.owner.personalToken("Lounge deck", []string{"playback:read"}, a.ID).Token)
	ev := h.openEvents(app)

	if first := ev.nextApp(); first.Type != "instances" || len(first.Instances) != 1 || first.Instances[0].ID != a.ID {
		t.Fatalf("first event = %+v, want A only", first)
	}
	// A's change after B's is the next thing the app hears, since B's
	// was kept from it.
	playSound(h.owner, h.rimshot, b.ID)
	h.waitSound(b.ID, "Rimshot")
	h.clock.add(time.Minute) // past the cooldown between Sounds
	playSound(h.owner, h.rimshot, a.ID)
	if got := ev.untilInstance(a.ID, b.ID); got != "Rimshot" {
		t.Errorf("A's now playing = %q, want the Rimshot", got)
	}
}

// closeCode reads s until the server closes it and returns the close
// code and reason.
func (s *eventStream) closeCode() (websocket.StatusCode, string) {
	s.t.Helper()
	for {
		_, _, err := s.conn.Read(s.ctx)
		if err == nil {
			continue
		}
		var ce websocket.CloseError
		if !errors.As(err, &ce) {
			s.t.Fatalf("the stream ended with %v, want a close", err)
		}
		return ce.Code, ce.Reason
	}
}

func TestATokenHearsOfNowPlayingAndSoundsOnlyByItsScopes(t *testing.T) {
	h := newSoundHost(t)
	a := h.connected(loungeJSON)
	h.joinAs(h.owner, a)
	reader := h.openEvents(h.app(h.owner.personalToken("Now playing", []string{"playback:read", "sounds:play"}).Token))
	lister := h.openEvents(h.app(h.owner.personalToken("Board", []string{"sounds:read"}).Token))
	if first := reader.nextApp(); first.Type != "instances" || !slices.Equal(first.instanceIDs(), []int64{a.ID}) {
		t.Errorf("playback:read: first event = %+v, want the Instance", first)
	}
	if first := lister.nextApp(); first.Type != "instances" || len(first.Instances) != 0 {
		t.Errorf("without playback:read: first event = %+v, want no Instances", first)
	}

	// Sound changes the lister has not yet been told of are told as one
	// "sounds" event, so it reads of the rename before the rename back.
	sound := fmt.Sprintf("/api/v1/sounds/%d", h.rimshot)
	h.mustDo(http.MethodPatch, sound, `{"name":"Rim"}`)
	if e := lister.nextApp(); e.Type != "sounds" {
		t.Errorf("sounds:read, the rename: event = %+v, want sounds", e)
	}
	playSound(h.owner, h.rimshot, a.ID)
	h.waitSound(a.ID, "Rim")
	h.mustDo(http.MethodPatch, sound, `{"name":"Rimshot"}`)

	if e := reader.nextApp(); e.Type != "instance" || e.Instance.ID != a.ID {
		t.Errorf("without sounds:read: next event = %+v, want the Instance change after the Sound change", e)
	}
	if e := lister.nextApp(); e.Type != "sounds" {
		t.Errorf("sounds:read, the rename back (and nothing of the Instance between): event = %+v, want sounds", e)
	}

	none := h.app(h.owner.personalToken("Remote", []string{"sounds:play", "playback:control"}).Token)
	if conn, status := h.dialEvents(none); conn != nil || status != http.StatusForbidden {
		t.Errorf("neither playback:read nor sounds:read: status = %d, want 403", status)
	}
}

func TestNoLibraryEventReachesAToken(t *testing.T) {
	h := newSoundHost(t)
	a := h.connected(loungeJSON)
	h.joinAs(h.owner, a)
	app := h.events(h.app(h.owner.personalToken("Everything", []string{"sounds:read", "sounds:play", "playback:read", "playback:control"}).Token))

	h.owner.folder("Rock", 0)
	playSound(h.owner, h.rimshot, a.ID)
	if e := app.nextApp(); e.Type != "instance" {
		t.Errorf("after a Library change: next event = %+v, want only the Instance change after it", e)
	}
}

func TestRevokingATokenOrTurningAppsOffClosesItsEvents(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), bobUser))
	revoked := bob.personalToken("Revoked", []string{"playback:read"})
	ofDeleted := bob.personalToken("Of a deleted User", []string{"playback:read"})
	paused := h.owner.personalToken("Paused", []string{"playback:read"})

	ev := h.events(h.app(revoked.Token))
	if res := bob.do(http.MethodDelete, fmt.Sprintf("/api/v1/apps/%d", revoked.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("revoke: status = %d, body %s", res.Code, res.Body)
	}
	if code, why := ev.closeCode(); code != 4401 || !strings.Contains(why, "revoked") {
		t.Errorf("revoked: closed with %d %q, want 4401 and why", code, why)
	}

	ev = h.events(h.app(ofDeleted.Token))
	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/users/%d", bobUser.ID), "")
	if code, _ := ev.closeCode(); code != 4401 {
		t.Errorf("its User deleted: closed with %d, want 4401", code)
	}

	ev = h.events(h.app(paused.Token))
	session := h.events(h.owner)
	h.owner.setFeature("companion-apps", false)
	if code, why := ev.closeCode(); code != 4409 || !strings.Contains(why, "turned off Companion Apps") {
		t.Errorf("Companion Apps off: closed with %d %q, want 4409 and the reason", code, why)
	}
	h.create(loungeJSON)
	if e := session.next(); e.Type != "instance" {
		t.Errorf("a session while Companion Apps are off: next event = %+v, want the Instance change", e)
	}
}
