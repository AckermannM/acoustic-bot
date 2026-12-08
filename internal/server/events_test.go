package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
)

// The first event lists every Instance, as an empty list when there are
// none: clients tell "none" from "not loaded yet" by it.
func TestTheFirstEventListsNoInstancesAsAnEmptyList(t *testing.T) {
	h := newHost(t)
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
	t.Cleanup(func() { _ = conn.CloseNow() })

	_, data, err := conn.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var first map[string]json.RawMessage
	if err := json.Unmarshal(data, &first); err != nil {
		t.Fatal(err)
	}
	if got := string(first["instances"]); got != "[]" {
		t.Errorf("first event = %s, want instances []", data)
	}
}
