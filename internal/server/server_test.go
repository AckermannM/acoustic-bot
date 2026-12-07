package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/AckermannM/acoustic-bot/internal/server"
)

type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

var ui = fstest.MapFS{
	"index.html":       {Data: []byte("<!doctype html><title>acoustic-bot</title>")},
	"assets/app-1.js":  {Data: []byte("console.log(1)")},
	"assets/app-1.css": {Data: []byte("body{}")},
}

func newServer(db server.Pinger) http.Handler {
	return server.New(server.Options{
		DB:        db,
		UI:        ui,
		Version:   "1.2.3",
		SourceURL: "https://git.example.org/fork",
	})
}

func do(t *testing.T, h http.Handler, method, target string) *http.Response {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec.Result()
}

func decode(t *testing.T, res *http.Response) map[string]any {
	t.Helper()
	if ct := res.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestHealthIsOKWhenTheDatabaseAnswers(t *testing.T) {
	res := do(t, newServer(pinger{}), http.MethodGet, "/api/v1/health")
	if res.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", res.StatusCode)
	}
	if body := decode(t, res); body["status"] != "ok" {
		t.Errorf("body = %v", body)
	}
}

func TestHealthIsUnavailableWhenTheDatabaseFails(t *testing.T) {
	res := do(t, newServer(pinger{err: errors.New("disk on fire")}), http.MethodGet, "/api/v1/health")
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", res.StatusCode)
	}
	body := decode(t, res)
	if body["status"] != "unavailable" {
		t.Errorf("body = %v", body)
	}
	if raw, _ := json.Marshal(body); string(raw) != `{"status":"unavailable"}` {
		t.Errorf("health leaks internals: %s", raw)
	}
}

func body(t *testing.T, res *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAboutNamesTheReleaseAndTheSourceCode(t *testing.T) {
	res := do(t, newServer(pinger{}), http.MethodGet, "/api/v1/about")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	got := decode(t, res)
	want := map[string]any{
		"name":      "acoustic-bot",
		"version":   "1.2.3",
		"licence":   "AGPL-3.0-or-later",
		"sourceUrl": "https://git.example.org/fork",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestUnknownAPIPathsAreJSONErrorsNotTheWebUI(t *testing.T) {
	cases := []struct {
		method, target string
		status         int
	}{
		{http.MethodGet, "/api/v1/nope", http.StatusNotFound},
		{http.MethodGet, "/api/v2/health", http.StatusNotFound},
		{http.MethodGet, "/api/", http.StatusNotFound},
		{http.MethodPost, "/api/v1/health", http.StatusMethodNotAllowed},
	}
	for _, c := range cases {
		t.Run(c.method+" "+c.target, func(t *testing.T) {
			res := do(t, newServer(pinger{}), c.method, c.target)
			if res.StatusCode != c.status {
				t.Errorf("status = %d, want %d", res.StatusCode, c.status)
			}
			if body := decode(t, res); body["error"] == nil {
				t.Errorf("body = %v, want an error message", body)
			}
		})
	}
}

func TestWebUIIsServedWithClientSideRoutes(t *testing.T) {
	cases := []struct {
		target, wantBody, wantType string
	}{
		{"/", "<!doctype html><title>acoustic-bot</title>", "text/html; charset=utf-8"},
		{"/library/playlists", "<!doctype html><title>acoustic-bot</title>", "text/html; charset=utf-8"},
		{"/assets/app-1.js", "console.log(1)", "text/javascript; charset=utf-8"},
	}
	for _, c := range cases {
		t.Run(c.target, func(t *testing.T) {
			res := do(t, newServer(pinger{}), http.MethodGet, c.target)
			if res.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", res.StatusCode)
			}
			if ct := res.Header.Get("Content-Type"); ct != c.wantType {
				t.Errorf("Content-Type = %q, want %q", ct, c.wantType)
			}
			if got := body(t, res); got != c.wantBody {
				t.Errorf("body = %q, want %q", got, c.wantBody)
			}
		})
	}
}

func TestMissingAssetsAreNotFound(t *testing.T) {
	res := do(t, newServer(pinger{}), http.MethodGet, "/assets/gone-0.js")
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404 rather than index.html", res.StatusCode)
	}
}
