package server_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/server"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// Audio leaves acoustic-bot only into voice channels (PRD 3.1, ADR-0002).
// These tests hold every /api/v1 route to that.

// TestNoRouteReturnsAudio requests every route as an Owner, with a Track
// and a Sound in the Library and a Stream in the Stream cache, and checks
// that none answers with audio.
func TestNoRouteReturnsAudio(t *testing.T) {
	db := openStore(t)
	o := options(t, db)
	// The Stream cache sits beside the blob store, as on a Host.
	const stream = "STREAM-CACHE-AUDIO-BYTES"
	cacheDir := filepath.Join(filepath.Dir(o.Blobs.Dir()), "stream-cache")
	if err := os.MkdirAll(cacheDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, strings.Repeat("a", 64)), []byte(stream), 0o600); err != nil {
		t.Fatal(err)
	}
	o.Jobs = linkjobs.New(linkjobs.Options{Streams: &links{}})
	h := startHost(t, db, newPlatform(), o, nil)
	if res := h.owner.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	const track = "TRACK-AUDIO-BYTES"
	h.owner.upload(upload{"song.mp3", track})
	const sound = "SOUND-AUDIO-BYTES"
	addSound(t, db, o, sound)
	lounge := h.create(loungeJSON)
	h.mustDo(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/connect", lounge.ID), "")
	h.waitFor(lounge.ID, "connected")
	// The soundboard's routes name the Instance in the body.
	bodies := map[string]string{
		"POST /api/v1/sounds/{id}/play": fmt.Sprintf(`{"instance":%d}`, lounge.ID),
		"POST /api/v1/sounds/stop":      fmt.Sprintf(`{"instance":%d}`, lounge.ID),
	}

	audio := map[string]string{"a Track": track, "a Sound": sound, "a Stream": stream}
	for pattern, need := range server.RouteNeeds(o) {
		if need == "egress" || strings.Contains(pattern, "/events") {
			continue
		}
		method, target := routeRequest(pattern)
		res := h.owner.do(method, target, bodies[pattern])
		body, _ := io.ReadAll(res.Body)
		ct := res.Header().Get("Content-Type")
		if strings.HasPrefix(ct, "audio/") || strings.HasPrefix(ct, "video/") || ct == "application/octet-stream" {
			t.Errorf("%s answers with %s", pattern, ct)
		}
		for what, bytes := range audio {
			if strings.Contains(string(body), bytes) {
				t.Errorf("%s answers with the audio of %s", pattern, what)
			}
		}
	}
}

// TestNoRouteExports keeps the export on the Host's command line: no
// route backs up, exports or downloads.
func TestNoRouteExports(t *testing.T) {
	for pattern := range server.RouteNeeds(options(t, openStore(t))) {
		lower := strings.ToLower(pattern)
		for _, word := range []string{"export", "backup", "download", "/audio", "/file", "/blob"} {
			// Play & save downloads into the Library, on the Host, and so
			// does confirming the playlist it offered.
			if word == "download" && (pattern == "POST /api/v1/instances/{id}/downloads" || pattern == "POST /api/v1/instances/{id}/downloads/{job}/confirm") {
				continue
			}
			if strings.Contains(lower, word) {
				t.Errorf("%s looks like a way to take audio out", pattern)
			}
		}
	}
}

// addSound puts a Sound with that audio in the Library, as the SinusBot
// importer does.
func addSound(t *testing.T, db *store.Store, o server.Options, content string) {
	t.Helper()
	sum := sha256.Sum256([]byte(content))
	hash := hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(o.Blobs.Dir(), hash), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	owner, err := db.UserByUsername(t.Context(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ImportSinusBot(t.Context(), store.SinusBotImport{
		Owner:  owner.ID,
		Sounds: []store.SinusBotSound{{ID: "airhorn", Name: "Airhorn", Blob: hash, Duration: time.Second}},
		Now:    time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
}
