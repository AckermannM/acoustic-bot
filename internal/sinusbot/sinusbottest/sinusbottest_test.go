package sinusbottest_test

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/sinusbot/sinusbottest"
)

func TestBlobsAreNamedByTheirSHA256AndShared(t *testing.T) {
	layout, err := sinusbottest.Write(t.TempDir(), sinusbottest.Sample())
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := os.ReadDir(filepath.Join(layout.DataDir, "store", sinusbottest.BotID))
	if err != nil {
		t.Fatal(err)
	}
	// 10 Tracks, two of them on the same clip.
	if len(blobs) != 9 {
		t.Errorf("%d blobs, want 9", len(blobs))
	}
	for _, b := range blobs {
		data, err := os.ReadFile(filepath.Join(layout.DataDir, "store", sinusbottest.BotID, b.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != b.Name() {
			t.Errorf("blob %s has SHA-256 %x", b.Name(), sum)
		}
	}

	db := open(t, layout.BotDB)
	var a, b string
	q := `SELECT json_extract(trackinfo, '$.path') FROM storage_files WHERE uuid = ?`
	if err := db.QueryRowContext(t.Context(), q, sinusbottest.TrackTaggedMP3).Scan(&a); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(t.Context(), q, sinusbottest.TrackDuplicate).Scan(&b); err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Errorf("duplicate Tracks point at blobs %s and %s, want one", a, b)
	}
}

func TestExternalTracksAreFilesWithPathHashIDs(t *testing.T) {
	clip := sinusbottest.Clip(42)
	layout, err := sinusbottest.Write(t.TempDir(), sinusbottest.Fixture{
		ExternalFileBase: "/external/",
		Folders:          []sinusbottest.Folder{{External: true, Path: "Genre", Title: "Genre"}},
		Tracks: []sinusbottest.Track{{
			External: true, Path: "Genre/ext-one.wav", Parent: "2aa31fca5e4f84ebdfaab36c9a6da36cf8d36509",
			Title: "Ext One", Audio: clip,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(layout.External, "Genre", "ext-one.wav"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, clip) {
		t.Error("the external file doesn't hold the clip")
	}

	db := open(t, layout.BotDB)
	// sha1("Genre/ext-one.wav") and sha1("Genre"), worked out with sha1sum.
	for uuid, path := range map[string]string{
		"5561dc1b06edd7774ef31bf1321e640bfa8bbeaa": "Genre/ext-one.wav",
		"2aa31fca5e4f84ebdfaab36c9a6da36cf8d36509": "Genre",
	} {
		var p string
		var ext bool
		err := db.QueryRowContext(t.Context(),
			`SELECT json_extract(trackinfo, '$.path'), json_extract(trackinfo, '$.ext') FROM storage_files WHERE uuid = ?`,
			uuid).Scan(&p, &ext)
		if err != nil {
			t.Fatalf("entry %s (%s): %v", uuid, path, err)
		}
		if p != path || !ext {
			t.Errorf("entry %s: path %q, ext %v; want %q, true", uuid, p, ext, path)
		}
	}
}

func TestClipsAreWAVAndDiffer(t *testing.T) {
	a, b := sinusbottest.Clip(1), sinusbottest.Clip(2)
	if !bytes.HasPrefix(a, []byte("RIFF")) || !bytes.Equal(a[8:12], []byte("WAVE")) {
		t.Errorf("Clip(1) isn't a WAV file: % x", a[:12])
	}
	if bytes.Equal(a, b) {
		t.Error("Clip(1) and Clip(2) are equal")
	}
}

func open(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
