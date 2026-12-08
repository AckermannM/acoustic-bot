package server_test

import (
	"net/http"
	"testing"
)

func TestPreviousGoesBackWithPlaybackControl(t *testing.T) {
	h := newHost(t)
	_, base, tr := h.connectedWithTracks("A", "B")
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), bobUser))

	if res := h.owner.do(http.MethodPost, base+"/previous", ""); res.Code != http.StatusConflict {
		t.Errorf("previous with nothing to go back to: status = %d, want 409", res.Code)
	}
	h.owner.do(http.MethodPost, base+"/play", trackJSON(tr["A"]))
	h.owner.do(http.MethodPost, base+"/play", trackJSON(tr["B"]))

	if res := bob.do(http.MethodPost, base+"/previous", ""); res.Code != http.StatusForbidden {
		t.Errorf("a Listener goes back: status = %d, want 403", res.Code)
	}
	res := h.owner.do(http.MethodPost, base+"/previous", "")
	if res.Code != http.StatusOK {
		t.Fatalf("previous: status = %d, body %s", res.Code, res.Body)
	}
	st := decodeAs[queueStatus](t, res).Status
	if st.Playing == nil || st.Playing.ID != tr["A"] || titles(st.Queue) != "B" {
		t.Fatalf("answer: playing %+v, queue %s; want A playing, B queued", st.Playing, titles(st.Queue))
	}
	if it := st.Queue[0]; it.By != "alice" || it.AddedBy == 0 {
		t.Errorf("B back in the Queue = %+v, want it added by alice, who went back", it)
	}
}

func TestPreviousEndsAPause(t *testing.T) {
	h := newHost(t)
	_, base, tr := h.connectedWithTracks("A", "B")
	// previous pauses, goes back and returns the answer's status.
	previous := func() timeline {
		t.Helper()
		if res := h.owner.do(http.MethodPost, base+"/pause", ""); res.Code != http.StatusOK {
			t.Fatalf("pause: status = %d, body %s", res.Code, res.Body)
		}
		res := h.owner.do(http.MethodPost, base+"/previous", "")
		if res.Code != http.StatusOK {
			t.Fatalf("previous: status = %d, body %s", res.Code, res.Body)
		}
		return decodeAs[timeline](t, res)
	}

	// With no history, previous starts the paused Track again.
	h.owner.do(http.MethodPost, base+"/play", trackJSON(tr["A"]))
	if st := previous().Status; st.Paused == nil || *st.Paused || st.Playing == nil || st.Playing.ID != tr["A"] {
		t.Errorf("the answer to previous on paused A with no history = %+v, want A playing", st)
	}

	// With history, previous goes back from the paused Track.
	h.owner.do(http.MethodPost, base+"/play", trackJSON(tr["B"]))
	if st := previous().Status; st.Paused == nil || *st.Paused || st.Playing == nil || st.Playing.ID != tr["A"] {
		t.Errorf("the answer to previous on paused B = %+v, want A playing", st)
	}
}
