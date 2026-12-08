package export_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/export"
	"github.com/AckermannM/acoustic-bot/internal/store"
	_ "modernc.org/sqlite"
)

var now = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

// Audio as each format starts; the rest of each file doesn't matter.
var (
	mp3  = "ID3\x04\x00\x00\x00\x00\x00\x00 an mp3"
	opus = "OggS\x00\x02" + strings.Repeat("\x00", 22) + "OpusHead an opus"
	flac = "fLaC a flac"
	m4a  = "\x00\x00\x00\x20ftypM4A  an m4a"
	webm = "\x1a\x45\xdf\xa3 a webm"
)

// host is a Library to export: a store and the blobs its Tracks and
// Sounds name.
type host struct {
	t     *testing.T
	db    *store.Store
	blobs string
	owner int64
}

func newHost(t *testing.T) *host {
	t.Helper()
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	u, err := db.CreateFirstOwner(t.Context(), "alice", "hash", now)
	if err != nil {
		t.Fatal(err)
	}
	return &host{t: t, db: db, blobs: t.TempDir(), owner: u.ID}
}

// blob stores content and returns its hash.
func (h *host) blob(content string) string {
	h.t.Helper()
	sum := sha256.Sum256([]byte(content))
	hash := hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(h.blobs, hash), []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
	return hash
}

func (h *host) folder(name string, parent int64) int64 {
	h.t.Helper()
	f, err := h.db.CreateFolder(h.t.Context(), name, parent, h.owner, now)
	if err != nil {
		h.t.Fatal(err)
	}
	return f.ID
}

func (h *host) track(content string, folder int64, artist, title string) int64 {
	h.t.Helper()
	tr, err := h.db.CreateTrack(h.t.Context(), h.blob(content), folder,
		store.TrackMeta{Title: title, Artist: artist, Album: "Album", Duration: 3 * time.Second}, h.owner, now)
	if err != nil {
		h.t.Fatal(err)
	}
	return tr.ID
}

func (h *host) export(out string) export.Summary {
	h.t.Helper()
	sum, err := export.Write(h.t.Context(), export.Options{
		Store:   h.db,
		BlobDir: h.blobs,
		Out:     out,
		Version: "v1.2.3",
		Now:     now,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return sum
}

// manifest is what the test reads of manifest.json.
type manifest struct {
	Format        string    `json:"format"`
	Version       string    `json:"acousticBotVersion"`
	ExportedAt    time.Time `json:"exportedAt"`
	Database      string    `json:"database"`
	SchemaVersion int       `json:"schemaVersion"`
	Folders       []struct {
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		Parent *int64 `json:"parent"`
		Path   string `json:"path"`
	} `json:"folders"`
	Tracks []struct {
		ID         int64  `json:"id"`
		File       string `json:"file"`
		SHA256     string `json:"sha256"`
		Title      string `json:"title"`
		Artist     string `json:"artist"`
		Album      string `json:"album"`
		DurationMS int64  `json:"durationMs"`
		Folder     *int64 `json:"folder"`
		AddedBy    string `json:"addedBy"`
		Missing    bool   `json:"missing"`
	} `json:"tracks"`
	Sounds []struct {
		ID     int64  `json:"id"`
		File   string `json:"file"`
		Name   string `json:"name"`
		Volume int    `json:"volume"`
	} `json:"sounds"`
	Stations []struct {
		Name   string `json:"name"`
		URL    string `json:"url"`
		Folder *int64 `json:"folder"`
	} `json:"stations"`
	Playlists []struct {
		Name   string  `json:"name"`
		Tracks []int64 `json:"tracks"`
	} `json:"playlists"`
}

func readManifest(t *testing.T, out string) manifest {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("manifest.json: %v", err)
	}
	return m
}

// assertFile checks that the export holds content at rel, a slash path.
func assertFile(t *testing.T, out, rel, content string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(rel)))
	if err != nil {
		t.Errorf("export lacks %s: %v", rel, err)
		return
	}
	if string(b) != content {
		t.Errorf("%s = %q, want %q", rel, b, content)
	}
}

func TestExportWritesTheLibraryAsArtistTitleFilesInItsFolders(t *testing.T) {
	h := newHost(t)
	rock := h.folder("Rock", 0)
	live := h.folder("Live", rock)
	song := h.track(mp3, live, "Band", "Song")
	h.track(opus, 0, "", "No Artist")
	h.track(flac, rock, "AC/DC", "Back: In Black?")
	h.track(m4a, rock, "Band", "Twice")
	h.track(m4a+" again", rock, "band", "twice")
	h.track(webm, rock, "Band", "Twice")

	out := filepath.Join(t.TempDir(), "export")
	sum := h.export(out)

	assertFile(t, out, "library/Rock/Live/Band - Song.mp3", mp3)
	assertFile(t, out, "library/No Artist.opus", opus)
	assertFile(t, out, "library/Rock/AC_DC - Back_ In Black_.flac", flac)
	// Names differing only in case would clash on many file systems.
	assertFile(t, out, "library/Rock/Band - Twice.m4a", m4a)
	assertFile(t, out, "library/Rock/band - twice (2).m4a", m4a+" again")
	assertFile(t, out, "library/Rock/Band - Twice.webm", webm)
	if sum.Tracks != 6 {
		t.Errorf("summary: %d Tracks, want 6", sum.Tracks)
	}

	m := readManifest(t, out)
	if m.Version != "v1.2.3" || !m.ExportedAt.Equal(now) || m.Database != "acoustic-bot.db" || m.SchemaVersion < 1 {
		t.Errorf("manifest header = %+v", m)
	}
	var found bool
	for _, tr := range m.Tracks {
		if tr.ID != song {
			continue
		}
		found = true
		if tr.File != "library/Rock/Live/Band - Song.mp3" || tr.Title != "Song" || tr.Artist != "Band" ||
			tr.Album != "Album" || tr.DurationMS != 3000 || tr.Folder == nil || *tr.Folder != live ||
			tr.AddedBy != "alice" || len(tr.SHA256) != 64 {
			t.Errorf("manifest has Song as %+v", tr)
		}
	}
	if !found {
		t.Errorf("manifest lacks Song: %+v", m.Tracks)
	}
	if len(m.Folders) != 2 || m.Folders[1].Path != "library/Rock/Live" {
		t.Errorf("manifest folders = %+v", m.Folders)
	}
}

func TestExportWritesSoundsStationsPlaylistsAndTheDump(t *testing.T) {
	h := newHost(t)
	radio := h.folder("Radio", 0)
	a := h.track(mp3, 0, "A", "One")
	b := h.track(opus, 0, "B", "Two")
	if _, err := h.db.CreatePlaylist(t.Context(), "Mix", []int64{b, a}, h.owner, now); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.CreateStation(t.Context(), "Jazz FM", "https://radio.example/jazz", radio, h.owner, now); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.ImportSinusBot(t.Context(), store.SinusBotImport{
		Owner:  h.owner,
		Sounds: []store.SinusBotSound{{ID: "s1", Name: "Airhorn", Blob: h.blob(flac), Duration: time.Second, Volume: 80}},
		Now:    now,
	}); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "export")
	h.export(out)

	assertFile(t, out, "sounds/Airhorn.flac", flac)
	m := readManifest(t, out)
	if len(m.Sounds) != 1 || m.Sounds[0].File != "sounds/Airhorn.flac" || m.Sounds[0].Volume != 80 {
		t.Errorf("manifest sounds = %+v", m.Sounds)
	}
	if len(m.Stations) != 1 || m.Stations[0].URL != "https://radio.example/jazz" || m.Stations[0].Folder == nil || *m.Stations[0].Folder != radio {
		t.Errorf("manifest stations = %+v", m.Stations)
	}
	if len(m.Playlists) != 1 || m.Playlists[0].Name != "Mix" || len(m.Playlists[0].Tracks) != 2 ||
		m.Playlists[0].Tracks[0] != b || m.Playlists[0].Tracks[1] != a {
		t.Errorf("manifest playlists = %+v", m.Playlists)
	}

	dump, err := sql.Open("sqlite", "file:"+filepath.Join(out, "acoustic-bot.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer dump.Close()
	var n int
	if err := dump.QueryRowContext(t.Context(), `SELECT count(*) FROM tracks`).Scan(&n); err != nil || n != 2 {
		t.Errorf("the dump has %d Tracks (%v), want 2", n, err)
	}
}

func TestExportListsATrackWhoseBlobIsMissing(t *testing.T) {
	h := newHost(t)
	gone := h.track(mp3, 0, "A", "Gone")
	if err := os.Remove(filepath.Join(h.blobs, h.blob(mp3))); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "export")
	sum := h.export(out)

	if len(sum.Missing) != 1 || !strings.Contains(sum.Missing[0], "Gone") {
		t.Errorf("summary missing = %q, want the Track Gone", sum.Missing)
	}
	m := readManifest(t, out)
	if len(m.Tracks) != 1 || m.Tracks[0].ID != gone || !m.Tracks[0].Missing || m.Tracks[0].File != "" {
		t.Errorf("manifest tracks = %+v", m.Tracks)
	}
}

func TestExportRefusesAFolderThatIsNotEmpty(t *testing.T) {
	h := newHost(t)
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "keep.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := export.Write(t.Context(), export.Options{Store: h.db, BlobDir: h.blobs, Out: out, Now: now})
	if err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("err = %v, want one saying the folder is not empty", err)
	}
}
