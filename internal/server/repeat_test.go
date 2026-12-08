package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestRepeatOneIsSetOnTheWebSocketAndKeptAcrossRestarts(t *testing.T) {
	h := newHost(t)
	id, base, _ := h.connectedWithTracks("A")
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

	if res := bob.do(http.MethodPut, base+"/repeat", `{"mode":"one"}`); res.Code != http.StatusForbidden {
		t.Errorf("a Listener sets repeat one: status = %d, want 403", res.Code)
	}
	res2 := h.owner.do(http.MethodPut, base+"/repeat", `{"mode":"one"}`)
	if res2.Code != http.StatusOK {
		t.Fatalf("set repeat one: status = %d, body %s", res2.Code, res2.Body)
	}
	if got := decodeAs[playbackBody](t, res2); got.Repeat != "one" || got.Status.Repeat != "one" {
		t.Errorf("answer = repeat %q, status repeat %q; want one in both", got.Repeat, got.Status.Repeat)
	}
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("no WebSocket event with repeat one: %v", err)
		}
		var e struct {
			Type     string       `json:"type"`
			Instance playbackBody `json:"instance"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			t.Fatal(err)
		}
		if e.Type == "instance" && e.Instance.Status.Repeat == "one" {
			break
		}
	}

	// A new Manager on a restarted Host keeps it.
	h2 := h.restarted()
	if got := h2.playback(id); got.Repeat != "one" || got.Status.Repeat != "one" {
		t.Errorf("after a restart: repeat %q, status repeat %q; want one", got.Repeat, got.Status.Repeat)
	}
}
