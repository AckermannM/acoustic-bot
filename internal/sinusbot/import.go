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
	"net/url"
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
	// External is a copy of SinusBot's external music folder
	// (ExternalFileBase), read only; "" leaves its entries out.
	External string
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
	Filename string `json:"filename"`
	Duration int64  `json:"duration"`
	// Ext marks an entry of the external music folder, whose Path is
	// relative to that folder and whose id is the SHA-1 of Path.
	Ext bool `json:"ext"`
	// SFX marks a Track that plays over others, a Sound to us, and Volume
	// is a Track's own volume; both are left out when unset. Seen on the
	// sandbox SinusBot after setting them through PATCH /bot/files.
	SFX    bool `json:"sfx"`
	Volume int  `json:"volume"`
}

// Import imports the SinusBot Library in o.DataDir: its folders, Tracks,
// URL entries (as Stations, or listed as Streams), SFX Tracks (as
// Sounds), Playlists and, with o.External, external-folder files. It
// reads the copy only, and re-running it adds what is new, updates what
// nobody edited in acoustic-bot since and deletes nothing. With o.DryRun
// it changes nothing and reports the same.
func Import(ctx context.Context, o ImportOptions) (ImportReport, error) {
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if _, err := ReadConfig(o.ConfigPath); err != nil {
		return ImportReport{}, err
	}
	if o.External != "" {
		if fi, err := os.Stat(o.External); err != nil || !fi.IsDir() {
			return ImportReport{}, fmt.Errorf("the external music folder %s isn't a directory", o.External)
		}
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
	p := &planner{
		src: src, o: o, r: &r, blobs: map[string]blobCheck{}, sources: map[string]string{},
		byID: map[string]entry{}, tracks: map[string]string{}, notTrack: map[string]string{},
	}
	for _, e := range entries {
		p.byID[strings.ToLower(e.uuid)] = e
	}
	in := store.SinusBotImport{Owner: o.Owner.ID, Now: o.Now, DryRun: true}
	in.Folders = p.folders(entries)
	imported := map[string]bool{}
	for _, f := range in.Folders {
		imported[f.ID] = true
	}
	in.Tracks, in.Sounds = p.files(ctx, entries, imported)
	if err := ctx.Err(); err != nil {
		return r, err
	}
	in.Stations = p.urls(entries, imported)
	if in.Playlists, err = p.playlists(ctx); err != nil {
		return r, fmt.Errorf("read the Playlists from %s: %w", src.BotDB, err)
	}

	// A dry run first tells which blobs the Tracks and Sounds to add need.
	outcomes, err := o.Store.ImportSinusBot(ctx, in)
	if err != nil {
		return r, err
	}
	if !o.DryRun {
		blobs := map[string]string{}
		for _, t := range in.Tracks {
			blobs["track "+t.ID] = t.Blob
		}
		for _, s := range in.Sounds {
			blobs["sound "+s.ID] = s.Blob
		}
		for _, oc := range outcomes {
			if b, ok := blobs[oc.Kind+" "+oc.SinusBotID]; ok && oc.Action == store.ImportAdded {
				if err := p.copyBlob(b); err != nil {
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
	// share one, and sources says where each blob's bytes are.
	blobs   map[string]blobCheck
	sources map[string]string
	// byID are the Library's entries by lowercase id, the way Playlists
	// refer to them.
	byID map[string]entry
	// tracks maps the lowercase ids of the Tracks to import to their
	// SinusBot ids; notTrack says why an entry that isn't one can't be a
	// Playlist entry.
	tracks   map[string]string
	notTrack map[string]string
}

type blobCheck struct {
	// name is the blob's SHA-256, info its tags.
	name string
	info audio.Info
	// problem is why its Tracks can't be imported, "" if they can.
	problem string
}

// noExternal is why external-folder entries are skipped without
// --external.
const noExternal = "in the external music folder; import it with --external"

// folders returns the folders to import, parents first. A folder whose
// parent is missing goes to the top.
func (p *planner) folders(entries []entry) []store.SinusBotFolder {
	byID := map[string]entry{}
	var order []string
	for _, e := range entries {
		if e.kind != "folder" {
			continue
		}
		p.notTrack[strings.ToLower(e.uuid)] = "a folder"
		if e.info.Ext && p.o.External == "" {
			p.r.skip("folder", e.uuid, e.title, noExternal)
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

// parent is e's folder if it is imported, else "" with a note.
func (p *planner) parent(e entry, kind string, imported map[string]bool) string {
	parent := e.info.Parent
	if parent != "" && !imported[parent] {
		p.r.note(fmt.Sprintf("%s %q (%s) is in a SinusBot folder that isn't imported (%s); it goes to the top of the Library", kind, e.title, e.uuid, parent))
		parent = ""
	}
	return parent
}

// files returns the Tracks and Sounds to import, their blobs re-hashed
// and their metadata merged with the blobs' own tags. imported are the
// folders to import.
func (p *planner) files(ctx context.Context, entries []entry, imported map[string]bool) ([]store.SinusBotTrack, []store.SinusBotSound) {
	var tracks []store.SinusBotTrack
	var sounds []store.SinusBotSound
	for _, e := range entries {
		if ctx.Err() != nil {
			return nil, nil
		}
		if e.kind != "file" {
			continue
		}
		id := strings.ToLower(e.uuid)
		kind := "track"
		if e.info.SFX {
			kind = "sound"
		}
		var check blobCheck
		switch {
		case e.info.Ext && p.o.External == "":
			check.problem = noExternal
		case e.info.Ext:
			check = p.checkExternal(ctx, e.info.Path)
		default:
			check = p.check(ctx, e.info.Path)
		}
		if check.problem != "" {
			p.r.skip(kind, e.uuid, e.title, check.problem)
			p.notTrack[id] = "a Track that isn't imported: " + check.problem
			continue
		}
		if e.info.SFX {
			sounds = append(sounds, p.sound(e, check))
			p.notTrack[id] = "an SFX Track, imported as a Sound"
			continue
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
		tracks = append(tracks, store.SinusBotTrack{
			ID: e.uuid, Parent: p.parent(e, "Track", imported), Blob: check.name, Meta: meta, PlayCount: e.playcount,
		})
		p.tracks[id] = e.uuid
	}
	return tracks, sounds
}

// sound is the Sound the SFX Track e becomes.
func (p *planner) sound(e entry, check blobCheck) store.SinusBotSound {
	name := pick(e.title, check.info.Title)
	if name == "" {
		name = "Untitled Sound"
	}
	vol := e.info.Volume
	if vol < 0 || vol > 100 {
		vol = min(max(vol, 0), 100)
		p.r.note(fmt.Sprintf("Sound %q (%s) has the volume %d in SinusBot; it gets %d, as a Sound's volume is 1 to 100 (0 for the default)",
			name, e.uuid, e.info.Volume, vol))
	}
	d := check.info.Duration
	if d <= 0 {
		d = time.Duration(e.info.Duration) * time.Millisecond
	}
	return store.SinusBotSound{ID: e.uuid, Name: name, Blob: check.name, Duration: d, Volume: vol}
}

// urls returns the URL entries to import as Stations, and lists the
// YouTube ones in the report as Streams.
func (p *planner) urls(entries []entry, imported map[string]bool) []store.SinusBotStation {
	var out []store.SinusBotStation
	for _, e := range entries {
		id := strings.ToLower(e.uuid)
		switch e.kind {
		case "url":
		case "file", "folder":
			continue
		default:
			p.r.skip(e.kind, e.uuid, e.title, fmt.Sprintf("unknown entry type %q", e.kind))
			p.notTrack[id] = fmt.Sprintf("an entry of the unknown type %q", e.kind)
			continue
		}
		link := strings.TrimSpace(e.info.Path)
		if link == "" {
			link = strings.TrimSpace(e.info.Filename)
		}
		title := strings.TrimSpace(e.title)
		u, err := url.Parse(link)
		switch {
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
			p.r.skip("url", e.uuid, e.title, fmt.Sprintf("its link %q isn't an http:// or https:// URL, as a Station needs", link))
			p.notTrack[id] = "a URL entry that isn't imported"
		case isYouTube(u):
			p.r.Streams = append(p.r.Streams, StreamEntry{SinusBotID: e.uuid, Title: title, URL: link})
			p.r.count("stream", "listed")
			p.notTrack[id] = "a YouTube URL entry, listed as a Stream"
		default:
			if title == "" {
				title = link
			}
			out = append(out, store.SinusBotStation{ID: e.uuid, Parent: p.parent(e, "URL entry", imported), Name: title, URL: link})
			p.notTrack[id] = "a URL entry, imported as a Station"
		}
	}
	return out
}

// isYouTube reports whether u is a YouTube link, which acoustic-bot
// streams or downloads through yt-dlp rather than plays as a Station.
func isYouTube(u *url.URL) bool {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	for _, d := range []string{"youtube.com", "youtu.be", "youtube-nocookie.com"} {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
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
	return p.probe(ctx, name, path)
}

// checkExternal hashes and probes the external-folder file at rel, its
// path relative to the external music folder.
func (p *planner) checkExternal(ctx context.Context, rel string) blobCheck {
	local := filepath.FromSlash(rel)
	if !filepath.IsLocal(local) {
		return blobCheck{problem: fmt.Sprintf("its path %q isn't inside the external music folder", rel)}
	}
	path := filepath.Join(p.o.External, local)
	sum, err := hashFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return blobCheck{problem: fmt.Sprintf("its file %q isn't in the external music folder %s", rel, p.o.External)}
	}
	if err != nil {
		return blobCheck{problem: "its file can't be read: " + err.Error()}
	}
	if c, ok := p.blobs[sum]; ok {
		return c
	}
	c := p.probe(ctx, sum, path)
	p.blobs[sum] = c
	return c
}

// probe reads the tags of the blob named name, whose bytes are at path.
func (p *planner) probe(ctx context.Context, name, path string) blobCheck {
	info, err := p.o.Probe(ctx, path)
	if errors.Is(err, audio.ErrNotAudio) {
		return blobCheck{problem: "its blob isn't audio acoustic-bot can read"}
	}
	if err != nil {
		return blobCheck{problem: "its blob couldn't be probed: " + err.Error()}
	}
	p.sources[name] = path
	return blobCheck{name: name, info: info}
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
	f, err := os.Open(p.sources[name])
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

// playlists returns the Playlists to import with the Tracks among their
// entries, in order and repeats kept. Entries that aren't imported Tracks
// are skipped and reported: Playlists hold only Tracks.
func (p *planner) playlists(ctx context.Context) ([]store.SinusBotPlaylist, error) {
	rows, err := p.src.db.QueryContext(ctx, `SELECT uuid, name FROM playlists ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	var out []store.SinusBotPlaylist
	for rows.Next() {
		var pl store.SinusBotPlaylist
		if err := rows.Scan(&pl.ID, &pl.Name); err != nil {
			rows.Close()
			return nil, err
		}
		if pl.Name = strings.TrimSpace(pl.Name); pl.Name == "" {
			pl.Name = "Untitled Playlist"
		}
		pl.Tracks = []string{}
		out = append(out, pl)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := p.playlistEntries(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (p *planner) playlistEntries(ctx context.Context, pl *store.SinusBotPlaylist) error {
	rows, err := p.src.db.QueryContext(ctx, `SELECT ifnull(file, ''), ifnull(url, '') FROM playlists_files
		WHERE playlist = ? ORDER BY position, rowid`, pl.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for n := 1; rows.Next(); n++ {
		var file, link string
		if err := rows.Scan(&file, &link); err != nil {
			return err
		}
		id := strings.ToLower(strings.TrimSpace(file))
		if id == "" {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(link), "track://"); ok {
				id = strings.ToLower(rest)
			}
		}
		name := fmt.Sprintf("%s, entry %d", pl.Name, n)
		ref := id
		if ref == "" {
			ref = link
		}
		switch {
		case p.tracks[id] != "":
			pl.Tracks = append(pl.Tracks, p.tracks[id])
			continue
		case id == "":
			p.r.skip("playlist entry", ref, name, "it isn't in SinusBot's Library, and Playlists hold only Library Tracks")
		case p.notTrack[id] != "":
			p.r.skip("playlist entry", ref, name, "it is "+p.notTrack[id]+", and Playlists hold only Tracks")
		case p.byID[id].uuid == "":
			p.r.skip("playlist entry", ref, name, "a dangling track:// reference: the entry is gone from SinusBot's Library")
		default:
			p.r.skip("playlist entry", ref, name, "it isn't a Track")
		}
	}
	return rows.Err()
}
