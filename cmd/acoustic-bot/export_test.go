package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestExportWritesTheHostIntoOut(t *testing.T) {
	host := hostWithOwners(t, "alice")
	const audio = "ID3 a song"
	hash := sha256Hex([]byte(audio))
	if err := os.MkdirAll(filepath.Join(host, "blobs"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(host, "blobs", hash), []byte(audio), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), host)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTrack(t.Context(), hash, 0, store.TrackMeta{Title: "Song", Artist: "Band"}, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	db.Close()

	out := filepath.Join(t.TempDir(), "export")
	var stdout strings.Builder
	if err := runExport(t.Context(), testEnv(t, host).lookup, []string{"--out", out}, &stdout); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(filepath.Join(out, "library", "Band - Song.mp3"))
	if err != nil || string(b) != audio {
		t.Errorf("library/Band - Song.mp3 = %q, %v; want the Track's audio", b, err)
	}
	for _, f := range []string{"manifest.json", "acoustic-bot.db"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("export lacks %s: %v", f, err)
		}
	}
	if !strings.Contains(stdout.String(), "1 Track") {
		t.Errorf("output = %q, want it to count the Track", stdout.String())
	}
}

func TestExportNeedsOut(t *testing.T) {
	err := runExport(t.Context(), testEnv(t, "").lookup, nil, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "--out") {
		t.Errorf("err = %v, want one naming --out", err)
	}
}
