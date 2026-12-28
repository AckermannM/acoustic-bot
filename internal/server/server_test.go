package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/blob"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/server"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// failingPing is a Store whose database doesn't answer.
type failingPing struct {
	*store.Store
	err error
}

func (f failingPing) Ping(context.Context) error { return f.err }

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

var ui = fstest.MapFS{
	"index.html":       {Data: []byte("<!doctype html><title>acoustic-bot</title>")},
	"assets/app-1.js":  {Data: []byte("console.log(1)")},
	"assets/app-1.css": {Data: []byte("body{}")},
}

func options(t *testing.T, db server.Store) server.Options {
	t.Helper()
	dir := t.TempDir()
	blobs, err := blob.Open(filepath.Join(dir, "blobs"), filepath.Join(dir, "staging"))
	if err != nil {
		t.Fatal(err)
	}
	hub := egress.NewHub(egress.Options{Traffic: func(id, up, down int64) {
		_ = db.AddEgressTraffic(context.Background(), id, up, down, time.Now())
	}})
	if err := hub.ListenProxy(t.Context(), "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Close)
	es, ok := db.(egress.Store)
	if !ok {
		t.Fatalf("%T can't route through Egresses", db)
	}
	// What the environment forces isn't known here: a test that forces
	// the Egress switch off doesn't route jobs.
	switches := feature.New(db, feature.Overrides{}).On
	return server.Options{
		Routes:      egress.NewRouter(egress.RouterOptions{Store: es, Hub: hub, Features: switches}).Routes(),
		Store:       db,
		Instances:   instance.NewManager(instance.Options{Platforms: voice.Platforms{voice.TeamSpeak3: &voicetest.Platform{}}}),
		Blobs:       blobs,
		Probe:       fakeProbe,
		Cover:       fakeCover,
		Egresses:    hub,
		EgressCheck: checkThroughProxy,
		UI:          ui,
		Version:     "1.2.3",
		SourceURL:   "https://git.example.org/fork",
		PublicURL:   "https://music.example.org",
		Mail:        &mailbox{},
		YtDlp:       newYtDlp(t, db, hub, switches),
	}
}

// fakeProbe stands in for ffprobe. A file is audio unless it starts with
// "not audio"; "tags:title|artist|album" gives it tags, "cover:" cover
// art, and "length:20s" a length other than 3 s.
func fakeProbe(_ context.Context, path string) (audio.Info, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return audio.Info{}, err
	}
	s := string(b)
	if strings.HasPrefix(s, "not audio") {
		return audio.Info{}, audio.ErrNotAudio
	}
	info := audio.Info{Duration: 3 * time.Second, HasCover: strings.HasPrefix(s, "cover:")}
	if tags, ok := strings.CutPrefix(s, "tags:"); ok {
		f := strings.Split(tags, "|")
		info.Title, info.Artist, info.Album = f[0], f[1], f[2]
	}
	if l, ok := strings.CutPrefix(s, "length:"); ok {
		d, err := time.ParseDuration(strings.Fields(l)[0])
		if err != nil {
			return audio.Info{}, err
		}
		info.Duration = d
	}
	return info, nil
}

// fakeCover stands in for FFmpeg reading cover art: "cover:png" has a
// PNG, "cover:html" a web page.
func fakeCover(_ context.Context, path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	switch string(b) {
	case "cover:png":
		return []byte("\x89PNG\r\n\x1a\n fake image"), nil
	case "cover:html":
		return []byte("<html><script>alert(1)</script></html>"), nil
	}
	return nil, audio.ErrNoCover
}

func newServer(t *testing.T) http.Handler {
	t.Helper()
	return server.New(options(t, openStore(t)))
}

func do(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, nil))
	return rec
}

func decode(t *testing.T, res *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if ct := res.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestHealthIsOKWhenTheDatabaseAnswers(t *testing.T) {
	res := do(t, newServer(t), http.MethodGet, "/api/v1/health")
	if res.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", res.Code)
	}
	if body := decode(t, res); body["status"] != "ok" {
		t.Errorf("body = %v", body)
	}
}

func TestHealthIsUnavailableWhenTheDatabaseFails(t *testing.T) {
	res := do(t, server.New(options(t, failingPing{openStore(t), errors.New("disk on fire")})), http.MethodGet, "/api/v1/health")
	if res.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", res.Code)
	}
	got := decode(t, res)
	if got["status"] != "unavailable" {
		t.Errorf("body = %v", got)
	}
	if raw, _ := json.Marshal(got); string(raw) != `{"status":"unavailable"}` {
		t.Errorf("health leaks internals: %s", raw)
	}
}

func TestAboutNamesTheReleaseAndTheSourceCode(t *testing.T) {
	res := do(t, newServer(t), http.MethodGet, "/api/v1/about")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Code)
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
			res := do(t, newServer(t), c.method, c.target)
			if res.Code != c.status {
				t.Errorf("status = %d, want %d", res.Code, c.status)
			}
			if got := decode(t, res); got["error"] == nil {
				t.Errorf("body = %v, want an error message", got)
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
			res := do(t, newServer(t), http.MethodGet, c.target)
			if res.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", res.Code)
			}
			if ct := res.Header().Get("Content-Type"); ct != c.wantType {
				t.Errorf("Content-Type = %q, want %q", ct, c.wantType)
			}
			if got := res.Body.String(); got != c.wantBody {
				t.Errorf("body = %q, want %q", got, c.wantBody)
			}
		})
	}
}

func TestMissingAssetsAreNotFound(t *testing.T) {
	res := do(t, newServer(t), http.MethodGet, "/assets/gone-0.js")
	if res.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 rather than index.html", res.Code)
	}
}
