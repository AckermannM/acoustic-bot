package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type seekBody struct {
	Status struct {
		Playing *struct {
			ID int64 `json:"id"`
		} `json:"playing"`
		Position   int64     `json:"position"`
		PositionAt time.Time `json:"positionAt"`
		Duration   int64     `json:"duration"`
	} `json:"status"`
}

// at is where the status says playback is now, as a client extrapolates
// it.
func (b seekBody) at() int64 {
	return b.Status.Position + max(time.Since(b.Status.PositionAt).Milliseconds(), 0)
}

func TestSeekingJumpsToAPositionOrByAnOffsetAndGoesOutOnTheWebSocket(t *testing.T) {
	h := newHost(t)
	_, base, tr := h.connectedWithTracks("A", "B")
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), bobUser))

	if res := h.owner.do(http.MethodPost, base+"/seek", `{"positionMs":1000}`); res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "Nothing") {
		t.Errorf("seek with nothing playing: status = %d, body %s; want 409", res.Code, res.Body)
	}
	h.owner.do(http.MethodPost, base+"/queue", trackJSON(tr["A"]))
	h.owner.do(http.MethodPost, base+"/queue", trackJSON(tr["B"]))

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

	if res := bob.do(http.MethodPost, base+"/seek", `{"positionMs":1000}`); res.Code != http.StatusForbidden {
		t.Errorf("a Listener seeks: status = %d, want 403", res.Code)
	}
	for _, bad := range []string{`{}`, `{"positionMs":1000,"offsetMs":1000}`, `[]`} {
		if res := h.owner.do(http.MethodPost, base+"/seek", bad); res.Code != http.StatusBadRequest {
			t.Errorf("seek %s: status = %d, want 400", bad, res.Code)
		}
	}

	res2 := h.owner.do(http.MethodPost, base+"/seek", `{"positionMs":1000}`)
	if res2.Code != http.StatusOK {
		t.Fatalf("seek to 1 s: status = %d, body %s", res2.Code, res2.Body)
	}
	if got := decodeAs[seekBody](t, res2); got.Status.Playing == nil || got.Status.Playing.ID != tr["A"] || got.at() < 1000 || got.at() > 1300 {
		t.Errorf("after seeking to 1 s: %+v, want A at 1000 ms", got.Status)
	}
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("no WebSocket event with the new position: %v", err)
		}
		var e struct {
			Type     string   `json:"type"`
			Instance seekBody `json:"instance"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			t.Fatal(err)
		}
		if e.Type == "instance" && e.Instance.Status.Position >= 1000 {
			break
		}
	}

	if got := decodeAs[seekBody](t, h.owner.do(http.MethodPost, base+"/seek", `{"offsetMs":500}`)); got.at() < 1500 || got.at() > 2000 {
		t.Errorf("after seeking 500 ms on: %+v, want A near 1500 ms", got.Status)
	}
	if got := decodeAs[seekBody](t, h.owner.do(http.MethodPost, base+"/seek", `{"offsetMs":-5000}`)); got.at() > 300 {
		t.Errorf("after seeking 5 s back: %+v, want A from 0", got.Status)
	}
	got := decodeAs[seekBody](t, h.owner.do(http.MethodPost, base+"/seek", `{"positionMs":3000}`))
	if got.Status.Playing == nil || got.Status.Playing.ID != tr["B"] {
		t.Errorf("after seeking to A's end: %+v, want B playing", got.Status)
	}
}

func TestSeekingWhilePausedStaysPausedAtTheNewPosition(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A")
	h.owner.do(http.MethodPost, base+"/play", trackJSON(tr["A"]))
	time.Sleep(200 * time.Millisecond)
	if res := h.owner.do(http.MethodPost, base+"/pause", ""); res.Code != http.StatusOK {
		t.Fatalf("pause: status = %d, body %s", res.Code, res.Body)
	}

	res := h.owner.do(http.MethodPost, base+"/seek", `{"positionMs":1500}`)
	if res.Code != http.StatusOK {
		t.Fatalf("seek while paused: status = %d, body %s", res.Code, res.Body)
	}
	st := decodeAs[timeline](t, res).Status
	if st.Paused == nil || !*st.Paused || st.Playing == nil || st.Position == nil || *st.Position != 1500 {
		t.Errorf("the answer to seeking while paused = %+v, want A paused at 1500 ms", st)
	}
	time.Sleep(500 * time.Millisecond)
	later := decodeAs[timeline](t, h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/instances/%d", id), "")).Status
	if later.Paused == nil || !*later.Paused || later.Position == nil || *later.Position != 1500 {
		t.Errorf("GET 500 ms later = %+v, want still paused at 1500 ms", later)
	}

	res = h.owner.do(http.MethodPost, base+"/resume", "")
	if res.Code != http.StatusOK {
		t.Fatalf("resume: status = %d, body %s", res.Code, res.Body)
	}
	if st := decodeAs[timeline](t, res).Status; st.Paused == nil || *st.Paused || st.Position == nil || *st.Position < 1500 {
		t.Errorf("the answer to resume = %+v, want A playing on from 1500 ms", st)
	}
}
