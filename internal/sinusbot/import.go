package sinusbot

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/blob"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// ImportOptions configures Import.
type ImportOptions struct {
	// DataDir is a copy of SinusBot's data directory, ConfigPath its
	// config.ini. Neither is written to.
	DataDir, ConfigPath string
	// Store and Blobs are the Host's database and blob store.
	Store *store.Store
	Blobs *blob.Store
	// Owner is the Owner running the import, who owns what it adds.
	Owner store.User
	// Probe reads a blob's own tags and length; audio.Probe in production.
	Probe func(ctx context.Context, path string) (audio.Info, error)
	// DryRun reports everything and changes nothing.
	DryRun bool
	// Now is when the import runs; zero means time.Now().
	Now time.Time
}

// entry is one row of SinusBot's Library.
type entry struct {
	uuid, kind           string
	title, artist, album string
	playcount            int64
	info                 trackinfo
}

// trackinfo is what the importer reads from an entry's trackinfo JSON.
type trackinfo struct {
	Parent   string `json:"parent"`
	Type     string `json:"type"`
	Path     string `json:"path"`
	Duration int64  `json:"duration"`
	// Ext marks an entry of the external music folder.
	Ext bool `json:"ext"`
	// SFX marks a Track that plays over others, a Sound to us. The PATCH
	// /bot/files API takes it as "sfx"; the stored key is assumed to be the
	// same (unverified: the sandbox library has no SFX Track).
	SFX bool `json:"sfx"`
}

// Import imports the SinusBot Library in o.DataDir: its folders and
// Tracks. It reads the copy only, and re-running it adds what is new,
// updates what nobody edited in acoustic-bot since and deletes nothing.
// With o.DryRun it changes nothing and reports the same.
func Import(ctx context.Context, o ImportOptions) (ImportReport, error) {
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if _, err := ReadConfig(o.ConfigPath); err != nil {
		return ImportReport{}, err
	}
	src, err := Open(o.DataDir)
	if err != nil {
		return ImportReport{}, err
	}
	defer src.Close()

	r := newImportReport(o, src.BotID)
	entries, err := src.entries(ctx)
	if err != nil {
		return r, fmt.Errorf("read the Library from %s: %w", src.BotDB, err)
	}
	p := &planner{src: src, o: o, r: &r, blobs: map[string]blobCheck{}}
	in := store.SinusBotImport{Owner: o.Owner.ID, Now: o.Now, DryRun: true}
	in.Folders = p.folders(entries)
	in.Tracks = p.tracks(ctx, entries, in.Folders)
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if err := p.playlists(ctx); err != nil {
		return r, fmt.Errorf("read the Playlists from %s: %w", src.BotDB, err)
	}

	// A dry run first tells which blobs the Tracks to add need.
	outcomes, err := o.Store.ImportSinusBot(ctx, in)
	if err != nil {
		return r, err
	}
	if !o.DryRun {
		tracks := map[string]store.SinusBotTrack{}
		for _, t := range in.Tracks {
			tracks[t.ID] = t
		}
		for _, oc := range outcomes {
			if oc.Kind == "track" && oc.Action == store.ImportAdded {
				if err := p.copyBlob(tracks[oc.SinusBotID].Blob); err != nil {
					return r, err
				}
			}
		}
		in.DryRun = false
		if outcomes, err = o.Store.ImportSinusBot(ctx, in); err != nil {
			return r, err
		}
	}
	r.addOutcomes(outcomes)
	return r, nil
}

// entries reads the Library: storage_files, or the legacy files table
// when storage_files is empty and it isn't.
func (s *Source) entries(ctx context.Context) ([]entry, error) {
	out, err := queryEntries(ctx, s.db, `SELECT uuid, type, title, artist, album, playcount, trackinfo
		FROM storage_files ORDER BY rowid`)
	if err != nil || len(out) > 0 {
		return out, err
	}
	var legacy int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'files'`).
		Scan(&legacy); err != nil || legacy == 0 {
		return out, err
	}
	// The legacy table has no type or play count; trackinfo has the type.
	return queryEntries(ctx, s.db, `SELECT uuid, '', title, artist, album, 0, trackinfo FROM files ORDER BY rowid`)
}

func queryEntries(ctx context.Context, db *sql.DB, q string) ([]entry, error) {
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []entry
	for rows.Next() {
		var e entry
		var info string
		if err := rows.Scan(&e.uuid, &e.kind, &e.title, &e.artist, &e.album, &e.playcount, &info); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(info), &e.info); err != nil {
			return nil, fmt.Errorf("entry %s: trackinfo: %w", e.uuid, err)
		}
		if e.kind == "" {
			e.kind = e.info.Type
		}
		if e.kind == "" {
			e.kind = "file"
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// planner works out what to import and notes in the report what it
// skips.
type planner struct {
	src *Source
	o   ImportOptions
	r   *ImportReport
	// blobs caches each blob's re-hash and probe, as several Tracks may
	// share one.
	blobs map[string]blobCheck
}

type blobCheck struct {
	info audio.Info
	// problem is why its Tracks can't be imported, "" if they can.
	problem string
}

// folders returns the folders to import, parents first. A folder whose
// parent is missing goes to the top.
func (p *planner) folders(entries []entry) []store.SinusBotFolder {
	byID := map[string]entry{}
	var order []string
	for _, e := range entries {
		if e.kind != "folder" {
			continue
		}
		if e.info.Ext {
			p.r.skip("folder", e.uuid, e.title, "in the external music folder, which isn't imported yet")
			continue
		}
		byID[e.uuid] = e
		order = append(order, e.uuid)
	}
	var out []store.SinusBotFolder
	done := map[string]bool{}
	var visit func(id string, path map[string]bool)
	visit = func(id string, path map[string]bool) {
		if done[id] {
			return
		}
		e := byID[id]
		parent := e.info.Parent
		switch {
		case parent == "":
		case path[parent]:
			p.r.note(fmt.Sprintf("folder %q (%s) is inside itself in SinusBot; it goes to the top of the Library", e.title, id))
			parent = ""
		case byID[parent].uuid == "":
			p.r.note(fmt.Sprintf("folder %q (%s) is in a SinusBot folder that isn't imported (%s); it goes to the top of the Library", e.title, id, parent))
			parent = ""
		default:
			path[id] = true
			visit(parent, path)
		}
		if done[id] {
			return // reached through a cycle
		}
		done[id] = true
		out = append(out, store.SinusBotFolder{ID: id, Parent: parent, Name: strings.TrimSpace(e.title)})
	}
	for _, id := range order {
		visit(id, map[string]bool{})
	}
	return out
}

// tracks returns the Tracks to import, their blobs re-hashed and their
// metadata merged with the blobs' own tags.
func (p *planner) tracks(ctx context.Context, entries []entry, folders []store.SinusBotFolder) []store.SinusBotTrack {
	imported := map[string]bool{}
	for _, f := range folders {
		imported[f.ID] = true
	}
	var out []store.SinusBotTrack
	for _, e := range entries {
		if ctx.Err() != nil {
			return nil
		}
		switch {
		case e.kind == "folder":
			continue
		case e.kind == "url":
			p.r.skip("url", e.uuid, e.title, "URL entries aren't imported yet")
			continue
		case e.kind != "file":
			p.r.skip(e.kind, e.uuid, e.title, fmt.Sprintf("unknown entry type %q", e.kind))
			continue
		case e.info.Ext:
			p.r.skip("track", e.uuid, e.title, "in the external music folder, which isn't imported yet")
			continue
		case e.info.SFX:
			p.r.skip("track", e.uuid, e.title, "an SFX Track, which becomes a Sound; Sounds aren't imported yet")
			continue
		}
		check := p.check(ctx, e.info.Path)
		if check.problem != "" {
			p.r.skip("track", e.uuid, e.title, check.problem)
			continue
		}
		parent := e.info.Parent
		if parent != "" && !imported[parent] {
			p.r.note(fmt.Sprintf("Track %q (%s) is in a SinusBot folder that isn't imported (%s); it goes to the top of the Library", e.title, e.uuid, parent))
			parent = ""
		}
		meta := store.TrackMeta{
			Title:    pick(e.title, check.info.Title),
			Artist:   pick(e.artist, check.info.Artist),
			Album:    pick(e.album, check.info.Album),
			Duration: check.info.Duration,
			HasCover: check.info.HasCover,
		}
		if meta.Duration <= 0 {
			meta.Duration = time.Duration(e.info.Duration) * time.Millisecond
		}
		out = append(out, store.SinusBotTrack{
			ID: e.uuid, Parent: parent, Blob: e.info.Path, Meta: meta, PlayCount: e.playcount,
		})
	}
	return out
}

// pick is SinusBot's value when it has one, else the blob's own.
func pick(sinusbot, tag string) string {
	if v := strings.TrimSpace(sinusbot); v != "" {
		return v
	}
	return strings.TrimSpace(tag)
}

var sha256Name = regexp.MustCompile(`^[0-9a-f]{64}$`)

// blobPath is where the copy keeps the blob named name.
func (p *planner) blobPath(name string) string {
	return filepath.Join(p.src.DataDir, "store", p.src.BotID, name)
}

// check re-hashes and probes the blob named name, once per blob.
func (p *planner) check(ctx context.Context, name string) blobCheck {
	if c, ok := p.blobs[name]; ok {
		return c
	}
	c := p.checkOnce(ctx, name)
	p.blobs[name] = c
	return c
}

func (p *planner) checkOnce(ctx context.Context, name string) blobCheck {
	if !sha256Name.MatchString(name) {
		return blobCheck{problem: fmt.Sprintf("its blob name %q isn't a SHA-256", name)}
	}
	path := p.blobPath(name)
	sum, err := hashFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return blobCheck{problem: "its blob store/" + p.src.BotID + "/" + name + " is missing"}
	}
	if err != nil {
		return blobCheck{problem: "its blob can't be read: " + err.Error()}
	}
	if sum != name {
		p.r.RehashFailures = append(p.r.RehashFailures, RehashFailure{Blob: name, Actual: sum})
		return blobCheck{problem: "its blob failed the SHA-256 re-hash"}
	}
	info, err := p.o.Probe(ctx, path)
	if errors.Is(err, audio.ErrNotAudio) {
		return blobCheck{problem: "its blob isn't audio acoustic-bot can read"}
	}
	if err != nil {
		return blobCheck{problem: "its blob couldn't be probed: " + err.Error()}
	}
	return blobCheck{info: info}
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// copyBlob copies the blob named name into the Host's blob store, unless
// it is there already.
func (p *planner) copyBlob(name string) error {
	dst, err := p.o.Blobs.Path(name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	f, err := os.Open(p.blobPath(name))
	if err != nil {
		return err
	}
	defer f.Close()
	staged, err := p.o.Blobs.Stage(f)
	if err != nil {
		return fmt.Errorf("copy blob %s: %w", name, err)
	}
	if staged.Hash != name {
		// It changed since it was re-hashed.
		staged.Discard()
		return fmt.Errorf("copy blob %s: its SHA-256 is now %s", name, staged.Hash)
	}
	if err := staged.Commit(); err != nil {
		staged.Discard()
		return fmt.Errorf("copy blob %s: %w", name, err)
	}
	return nil
}

// playlists notes the Playlists, which aren't imported yet.
func (p *planner) playlists(ctx context.Context) error {
	rows, err := p.src.db.QueryContext(ctx, `SELECT uuid, name FROM playlists ORDER BY rowid`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		p.r.skip("playlist", id, name, "Playlists aren't imported yet")
	}
	return rows.Err()
}
