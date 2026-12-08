// Package export takes everything out of a Host: the Library's audio as
// ordinary files named "Artist - Title.ext" in its folders, the Sounds, a
// JSON manifest and a dump of the database. Only the Host's command line
// runs it (ADR-0002): it is the one way audio leaves acoustic-bot other
// than into a voice channel.
package export

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

// Format names the export's layout in its manifest; FormatVersion goes up
// when the layout changes.
const (
	Format        = "acoustic-bot export"
	FormatVersion = 1
)

// The export's layout, as slash paths inside its folder.
const (
	ManifestFile = "manifest.json"
	DatabaseFile = store.FileName
	LibraryDir   = "library"
	SoundsDir    = "sounds"
)

// Options are what an export reads and where it writes.
type Options struct {
	Store *store.Store
	// BlobDir is the blob store's directory, where each blob is a file
	// named by its SHA-256.
	BlobDir string
	// Out is the folder to write; it must not exist or be empty.
	Out string
	// Version is acoustic-bot's, recorded in the manifest.
	Version string
	Now     time.Time
}

// Summary is what an export wrote.
type Summary struct {
	Tracks, Sounds, Stations, Playlists int
	// Missing names the Tracks and Sounds whose audio wasn't in the blob
	// store; the manifest lists them without a file.
	Missing []string
}

// Write exports the Host into o.Out.
func Write(ctx context.Context, o Options) (Summary, error) {
	if err := emptyDir(o.Out); err != nil {
		return Summary{}, err
	}
	// The dump first: what the manifest lists was in the Library at least
	// as late as the dump.
	if err := o.Store.Dump(ctx, filepath.Join(o.Out, DatabaseFile)); err != nil {
		return Summary{}, err
	}
	schema, err := o.Store.SchemaVersion(ctx)
	if err != nil {
		return Summary{}, err
	}
	m := manifest{
		Format:        Format,
		FormatVersion: FormatVersion,
		Version:       o.Version,
		SchemaVersion: schema,
		ExportedAt:    o.Now.UTC(),
		Database:      DatabaseFile,
	}
	w := &writer{o: o, names: map[string]map[string]bool{}}
	var sum Summary

	folders, err := o.Store.Folders(ctx)
	if err != nil {
		return sum, err
	}
	paths := w.folderPaths(folders)
	slices.SortFunc(folders, func(a, b store.Folder) int { return cmp.Compare(a.ID, b.ID) })
	for _, f := range folders {
		m.Folders = append(m.Folders, folderEntry{ID: f.ID, Name: f.Name, Parent: optID(f.Parent), Path: paths[f.ID]})
	}

	tracks, err := o.Store.Tracks(ctx)
	if err != nil {
		return sum, err
	}
	for _, t := range tracks {
		dir := cmp.Or(paths[t.Folder], LibraryDir)
		name := t.Title
		if t.Artist != "" {
			name = t.Artist + " - " + t.Title
		}
		file, err := w.copyBlob(t.Blob, dir, name)
		if err != nil {
			return sum, fmt.Errorf("export: Track %d %q: %w", t.ID, t.Title, err)
		}
		if file == "" {
			sum.Missing = append(sum.Missing, fmt.Sprintf("Track %d %q", t.ID, name))
		}
		m.Tracks = append(m.Tracks, trackEntry{
			ID: t.ID, File: file, Missing: file == "", SHA256: t.Blob,
			Title: t.Title, Artist: t.Artist, Album: t.Album, DurationMS: t.Duration.Milliseconds(),
			Folder: optID(t.Folder), SourceURL: t.SourceURL, PlayCount: t.PlayCount,
			AddedBy: t.AddedByName, AddedAt: t.CreatedAt.UTC(),
		})
	}
	sum.Tracks = len(tracks)

	sounds, err := o.Store.Sounds(ctx)
	if err != nil {
		return sum, err
	}
	for _, s := range sounds {
		file, err := w.copyBlob(s.Blob, SoundsDir, s.Name)
		if err != nil {
			return sum, fmt.Errorf("export: Sound %d %q: %w", s.ID, s.Name, err)
		}
		if file == "" {
			sum.Missing = append(sum.Missing, fmt.Sprintf("Sound %d %q", s.ID, s.Name))
		}
		m.Sounds = append(m.Sounds, soundEntry{
			ID: s.ID, File: file, Missing: file == "", SHA256: s.Blob, Name: s.Name,
			DurationMS: s.Duration.Milliseconds(), Volume: s.Volume,
			AddedBy: s.AddedByName, AddedAt: s.CreatedAt.UTC(),
		})
	}
	sum.Sounds = len(sounds)

	stations, err := o.Store.Stations(ctx)
	if err != nil {
		return sum, err
	}
	for _, s := range stations {
		m.Stations = append(m.Stations, stationEntry{
			ID: s.ID, Name: s.Name, URL: s.URL, Folder: optID(s.Folder),
			AddedBy: s.AddedByName, AddedAt: s.CreatedAt.UTC(),
		})
	}
	sum.Stations = len(stations)

	playlists, err := o.Store.Playlists(ctx)
	if err != nil {
		return sum, err
	}
	for _, p := range playlists {
		in, err := o.Store.PlaylistTracks(ctx, p.ID)
		if err != nil {
			return sum, err
		}
		ids := make([]int64, 0, len(in))
		for _, t := range in {
			ids = append(ids, t.ID)
		}
		m.Playlists = append(m.Playlists, playlistEntry{
			ID: p.ID, Name: p.Name, SourceURL: p.SourceURL, Tracks: ids,
			CreatedBy: p.CreatedByName, CreatedAt: p.CreatedAt.UTC(),
		})
	}
	sum.Playlists = len(playlists)

	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return sum, err
	}
	return sum, os.WriteFile(filepath.Join(o.Out, ManifestFile), append(b, '\n'), 0o640)
}

// emptyDir creates dir, or checks that it is empty.
func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return os.MkdirAll(dir, 0o750)
	case err != nil:
		return err
	case len(entries) > 0:
		return fmt.Errorf("export: %s is not empty", dir)
	}
	return nil
}

// writer copies blobs into the export under names that don't clash.
type writer struct {
	o Options
	// names holds the names taken in each folder, a slash path, folded
	// to lower case: many file systems don't tell case apart.
	names map[string]map[string]bool
}

// take returns name, or name with " (2)", " (3)"... before ext, whichever
// is free in dir, and takes it.
func (w *writer) take(dir, name, ext string) string {
	taken := w.names[dir]
	if taken == nil {
		taken = map[string]bool{}
		w.names[dir] = taken
	}
	try := name + ext
	for n := 2; taken[strings.ToLower(try)]; n++ {
		try = fmt.Sprintf("%s (%d)%s", name, n, ext)
	}
	taken[strings.ToLower(try)] = true
	return try
}

// folderPaths returns each folder's slash path inside the export.
func (w *writer) folderPaths(folders []store.Folder) map[int64]string {
	byID := map[int64]store.Folder{}
	for _, f := range folders {
		byID[f.ID] = f
	}
	paths := map[int64]string{}
	var resolve func(id int64) string
	resolve = func(id int64) string {
		if id == 0 {
			return LibraryDir
		}
		if p, ok := paths[id]; ok {
			return p
		}
		f := byID[id]
		parent := resolve(f.Parent)
		p := path.Join(parent, w.take(parent, fileName(f.Name), ""))
		paths[id] = p
		return p
	}
	// By ID, so that the same Library always gets the same names.
	ids := make([]int64, 0, len(folders))
	for _, f := range folders {
		ids = append(ids, f.ID)
	}
	slices.Sort(ids)
	for _, id := range ids {
		resolve(id)
	}
	return paths
}

// copyBlob copies the blob hash to dir/name.ext, ext from its content,
// and returns the slash path it wrote; "" if the blob is missing.
func (w *writer) copyBlob(hash, dir, name string) (string, error) {
	src, err := os.Open(filepath.Join(w.o.BlobDir, hash))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer src.Close()
	head := make([]byte, 64)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}
	head = head[:n]
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	rel := path.Join(dir, w.take(dir, fileName(name), extension(head)))
	dst := filepath.Join(w.o.Out, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return "", err
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, src); err != nil {
		f.Close()
		return "", err
	}
	return rel, f.Close()
}

// maxName is the most bytes of a file name before its extension; most
// file systems allow 255 bytes in all.
const maxName = 200

// fileName makes s safe as a file or folder name on Linux, macOS and
// Windows: no separators, no characters Windows refuses, no leading or
// trailing dots and spaces.
func fileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
	if len(s) > maxName {
		cut := maxName
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	s = strings.Trim(s, " .")
	if s == "" {
		return "_"
	}
	return s
}

// extension guesses an audio file's extension from its first bytes, as
// the blob store keeps none.
func extension(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("OggS")):
		if bytes.Contains(head, []byte("OpusHead")) {
			return ".opus"
		}
		return ".ogg"
	case bytes.HasPrefix(head, []byte("fLaC")):
		return ".flac"
	case bytes.HasPrefix(head, []byte("ID3")),
		len(head) >= 2 && head[0] == 0xff && head[1]&0xe0 == 0xe0 && head[1]&0x06 != 0:
		return ".mp3"
	case len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp")):
		return ".m4a"
	case bytes.HasPrefix(head, []byte("\x1a\x45\xdf\xa3")):
		return ".webm"
	case len(head) >= 12 && bytes.HasPrefix(head, []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WAVE")):
		return ".wav"
	case len(head) >= 2 && head[0] == 0xff && head[1]&0xf6 == 0xf0:
		return ".aac"
	}
	return ".bin"
}

func optID(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

// manifest is manifest.json. Folder IDs are null at the top of the
// Library; files are slash paths inside the export.
type manifest struct {
	Format        string          `json:"format"`
	FormatVersion int             `json:"formatVersion"`
	Version       string          `json:"acousticBotVersion"`
	SchemaVersion int             `json:"schemaVersion"`
	ExportedAt    time.Time       `json:"exportedAt"`
	Database      string          `json:"database"`
	Folders       []folderEntry   `json:"folders"`
	Tracks        []trackEntry    `json:"tracks"`
	Sounds        []soundEntry    `json:"sounds"`
	Stations      []stationEntry  `json:"stations"`
	Playlists     []playlistEntry `json:"playlists"`
}

type folderEntry struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Parent *int64 `json:"parent"`
	Path   string `json:"path"`
}

type trackEntry struct {
	ID         int64     `json:"id"`
	File       string    `json:"file,omitempty"`
	Missing    bool      `json:"missing,omitempty"`
	SHA256     string    `json:"sha256"`
	Title      string    `json:"title"`
	Artist     string    `json:"artist"`
	Album      string    `json:"album"`
	DurationMS int64     `json:"durationMs"`
	Folder     *int64    `json:"folder"`
	SourceURL  string    `json:"sourceUrl,omitempty"`
	PlayCount  int64     `json:"playCount"`
	AddedBy    string    `json:"addedBy"`
	AddedAt    time.Time `json:"addedAt"`
}

type soundEntry struct {
	ID         int64  `json:"id"`
	File       string `json:"file,omitempty"`
	Missing    bool   `json:"missing,omitempty"`
	SHA256     string `json:"sha256"`
	Name       string `json:"name"`
	DurationMS int64  `json:"durationMs"`
	// Volume is 1 to 100, 0 for the default.
	Volume  int       `json:"volume"`
	AddedBy string    `json:"addedBy"`
	AddedAt time.Time `json:"addedAt"`
}

type stationEntry struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	URL     string    `json:"url"`
	Folder  *int64    `json:"folder"`
	AddedBy string    `json:"addedBy"`
	AddedAt time.Time `json:"addedAt"`
}

type playlistEntry struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SourceURL string `json:"sourceUrl,omitempty"`
	// Tracks are Track IDs in order, the same one as often as it appears.
	Tracks    []int64   `json:"tracks"`
	CreatedBy string    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}
