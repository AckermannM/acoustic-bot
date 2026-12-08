package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestPauseAndResumeNeedPlaybackControlAndHoldThePosition(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A")
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), bobUser))

	srv := httptest.NewServer(h.h)
	t.Cleanup(srv.Close)
	header := http.Header{"Cookie": {h.owner.cookie.String()}}
	conn, res, err := websocket.Dial(t.Context(), srv.URL+"/api/v1/events", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != nil {
		res.Body.Close()
	}
	defer func() { _ = conn.CloseNow() }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	// waitPaused reads events until one says the Instance is paused, or not.
	waitPaused := func(want bool) {
		t.Helper()
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("no WebSocket event with paused %v: %v", want, err)
			}
			var e struct {
				Type     string   `json:"type"`
				Instance timeline `json:"instance"`
			}
			if err := json.Unmarshal(data, &e); err != nil {
				t.Fatal(err)
			}
			st := e.Instance.Status
			if e.Type == "instance" && st.Playing != nil && st.Paused != nil && *st.Paused == want {
				return
			}
		}
	}

	if res := h.owner.do(http.MethodPost, base+"/pause", ""); res.Code != http.StatusConflict {
		t.Errorf("pause with nothing playing: status = %d, want 409", res.Code)
	}
	h.owner.do(http.MethodPost, base+"/play", trackJSON(tr["A"]))
	time.Sleep(200 * time.Millisecond)

	for _, path := range []string{"/pause", "/resume"} {
		if res := bob.do(http.MethodPost, base+path, ""); res.Code != http.StatusForbidden {
			t.Errorf("a Listener POSTs %s: status = %d, want 403", path, res.Code)
		}
	}
	res2 := h.owner.do(http.MethodPost, base+"/pause", "")
	if res2.Code != http.StatusOK {
		t.Fatalf("pause: status = %d, body %s", res2.Code, res2.Body)
	}
	paused := decodeAs[timeline](t, res2).Status
	if paused.Paused == nil || !*paused.Paused || paused.Playing == nil || paused.Position == nil || *paused.Position <= 0 {
		t.Errorf("the answer to pause = %+v, want the Track paused at a position", paused)
	}
	waitPaused(true)
	time.Sleep(500 * time.Millisecond)
	later := decodeAs[timeline](t, h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/instances/%d", id), "")).Status
	if later.Paused == nil || !*later.Paused || *later.Position != *paused.Position {
		t.Errorf("GET 500 ms later = %+v, want still paused at %d ms", later, *paused.Position)
	}

	res3 := h.owner.do(http.MethodPost, base+"/resume", "")
	if res3.Code != http.StatusOK {
		t.Fatalf("resume: status = %d, body %s", res3.Code, res3.Body)
	}
	if st := decodeAs[timeline](t, res3).Status; st.Paused == nil || *st.Paused || st.Playing == nil {
		t.Errorf("the answer to resume = %+v, want the Track playing", st)
	}
	waitPaused(false)
	if res := h.owner.do(http.MethodPost, base+"/resume", ""); res.Code != http.StatusConflict {
		t.Errorf("resume while playing: status = %d, want 409", res.Code)
	}

	h.owner.do(http.MethodPost, base+"/disconnect", "")
	h.waitFor(id, "disconnected")
	if res := h.owner.do(http.MethodPost, base+"/pause", ""); res.Code != http.StatusConflict {
		t.Errorf("pause while disconnected: status = %d, want 409", res.Code)
	}
}
