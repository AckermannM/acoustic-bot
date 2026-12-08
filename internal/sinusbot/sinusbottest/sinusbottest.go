// Package sinusbottest writes SinusBot-shaped data directories for the
// importer's tests: SQLite databases in the schema observed on SinusBot
// 1.1f (docs/sinusbot-library-format.md), content-addressed audio blobs
// made of generated clips, external-folder files and a config.ini.
package sinusbottest

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// BotID is the bot id Sample and a Fixture without one use.
const BotID = "0b0710e5-1c2d-4e3f-8a9b-0c1d2e3f4a5b"

// OwnerID is the admin User every entry is created by.
const OwnerID = "4bd7af41-3ab0-40cf-a71a-1ed5a1f80925"

// UserVersion is the PRAGMA user_version of the observed bot database.
const UserVersion = 8

// Fixture describes one SinusBot data directory with one bot.
type Fixture struct {
	// BotID names the bot database and blob folder; empty means BotID.
	BotID   string
	Folders []Folder
	Tracks  []Track
	URLs    []URL
	// Playlists list their entries in order.
	Playlists []Playlist
	// ExternalFileBase is written to config.ini. External Tracks are
	// written below the Layout's External directory either way.
	ExternalFileBase string
	// Created is the time every row was created; zero means a fixed time.
	Created time.Time
}

// Folder is a Library folder.
type Folder struct {
	UUID, Parent, Title string
	// External marks a folder of the external music folder: its UUID is
	// then the SHA-1 of Path, if UUID is empty.
	External bool
	Path     string
}

// Track is an uploaded or external file.
type Track struct {
	// UUID is the entry id; for an External Track it defaults to the
	// SHA-1 hex of Path, as SinusBot makes it.
	UUID, Parent         string
	Title, Artist, Album string
	// Audio is the file's bytes, stored as a blob named by its SHA-256,
	// or for an External Track at Path below the external folder.
	Audio     []byte
	Playcount int
	// DurationMS goes to trackinfo.duration.
	DurationMS int
	External   bool
	// Path is an External Track's path relative to ExternalFileBase.
	Path string
	// SFX is the Tag-Editor's SFX flag and Volume its per-Track volume,
	// stored as trackinfo "sfx" and "volume" and left out when unset (0),
	// as the sandbox SinusBot stores them.
	SFX    bool
	Volume int
	// Extra fields are merged into the trackinfo JSON, for shapes the
	// fixture has no field for.
	Extra map[string]any
}

// URL is a URL entry: a radio stream or a web link such as YouTube.
type URL struct {
	UUID, Parent, Title, URL string
}

// Playlist is a Playlist; Entries are Library entry UUIDs, in order, and
// may repeat or point at entries that don't exist.
type Playlist struct {
	UUID, Name string
	// Source is the playlists.source column; empty writes NULL.
	Source  string
	Entries []string
}

// Layout is where Write put things.
type Layout struct {
	// Root holds everything below.
	Root string
	// DataDir is SinusBot's DataDir: db/, store/, cache/, ts3/, tmp/.
	DataDir string
	// ConfigPath is the config.ini.
	ConfigPath string
	// BotDB is the bot's database, DataDir/db/<botId>.sqlite.
	BotDB string
	// External is the external music folder.
	External string
}

// Write writes f below root, which must not exist yet or be empty.
func Write(root string, f Fixture) (Layout, error) {
	if f.BotID == "" {
		f.BotID = BotID
	}
	if f.Created.IsZero() {
		f.Created = time.Date(2026, 12, 6, 17, 38, 51, 160549213, time.UTC)
	}
	l := Layout{
		Root:       root,
		DataDir:    filepath.Join(root, "data"),
		ConfigPath: filepath.Join(root, "config.ini"),
		External:   filepath.Join(root, "external"),
	}
	l.BotDB = filepath.Join(l.DataDir, "db", f.BotID+".sqlite")
	for _, dir := range []string{
		filepath.Join(l.DataDir, "db"),
		filepath.Join(l.DataDir, "store", f.BotID),
		filepath.Join(l.DataDir, "cache"),
		filepath.Join(l.DataDir, "ts3", f.BotID),
		filepath.Join(l.DataDir, "tmp"),
		l.External,
	} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return l, err
		}
	}
	if err := os.WriteFile(l.ConfigPath, []byte(configINI(f)), 0o600); err != nil {
		return l, err
	}
	if err := writeGlobal(filepath.Join(l.DataDir, "db", "global.sqlite"), f); err != nil {
		return l, fmt.Errorf("global.sqlite: %w", err)
	}
	if err := writeBot(l, f); err != nil {
		return l, fmt.Errorf("bot database: %w", err)
	}
	return l, nil
}

func configINI(f Fixture) string {
	return fmt.Sprintf(`TS3Path = ""
ListenHost = "0.0.0.0"
DataDir = "/data/"
ListenPort = 8087
ExternalFileBase = %q

[YoutubeDL]
  BufferSize = 0
`, f.ExternalFileBase)
}

// timestamp formats t as SinusBot stores times.
func timestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05.000000000-07:00")
}

func openNew(path string) (*sql.DB, error) {
	dsn := (&url.URL{Scheme: "file", Path: path}).String()
	return sql.Open("sqlite", dsn)
}

func exec(ctx context.Context, db *sql.DB, stmts ...string) error {
	for _, s := range stmts {
		if _, err := db.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("%.40s: %w", strings.TrimSpace(s), err)
		}
	}
	return nil
}

func writeGlobal(path string, f Fixture) error {
	ctx := context.Background()
	db, err := openNew(path)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := exec(ctx, db, globalSchema); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO bots (uuid, config, created, lastchange) VALUES (?, ?, ?, ?)`,
		f.BotID, `{"limitSpace":0,"limitFiles":0,"limitInstances":0,"locked":false}`,
		timestamp(f.Created), timestamp(f.Created))
	return err
}

func writeBot(l Layout, f Fixture) error {
	ctx := context.Background()
	db, err := openNew(l.BotDB)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := exec(ctx, db, botSchema...); err != nil {
		return err
	}
	if err := exec(ctx, db, fmt.Sprintf("PRAGMA user_version = %d", UserVersion)); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fillBot(ctx, tx, l, f); err != nil {
		_ = tx.Rollback() // fillBot's error is the one worth reporting
		return err
	}
	return tx.Commit()
}

// fillBot writes f's rows and files.
func fillBot(ctx context.Context, tx *sql.Tx, l Layout, f Fixture) error {
	created := timestamp(f.Created)
	if _, err := tx.ExecContext(ctx, `INSERT INTO users (uuid, name, salt, password, privileges,
		created, createdby, lastchange, lastchangeby, isadmin) VALUES (?, 'admin', ?, ?, 2147483647, ?, '', ?, '', 1)`,
		OwnerID, strings.Repeat("0", 32), strings.Repeat("0", 64), created, created); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO instances (uuid, config, created, createdby, lastchange, lastchangeby)
		VALUES (?, ?, ?, ?, ?, ?)`, "1a2b3c4d-0000-4000-8000-000000000001",
		`{"nick":"SinusBot","name":"","backend":"ts3"}`, created, OwnerID, created, OwnerID); err != nil {
		return err
	}
	insert := func(uuid, kind, title, artist, album string, playcount int, info map[string]any, createdBy string) error {
		base := map[string]any{
			"v": 1, "uuid": uuid, "Ephemeral": false, "DeleteAfter": false, "Loop": false,
			"DisableReconnect": false, "RewrittenTo": "", "SearchRef": "", "Callback": "", "Alias": "",
		}
		for k, v := range info {
			base[k] = v
		}
		js, err := json.Marshal(base)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO storage_files (uuid, artist, title, album, trackinfo,
			created, createdby, type, playcount) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			uuid, artist, title, album, string(js), created, createdBy, kind, playcount)
		return err
	}
	for _, fo := range f.Folders {
		info := map[string]any{"parent": fo.Parent, "type": "folder", "path": "", "title": fo.Title}
		by := OwnerID
		if fo.External {
			if fo.UUID == "" {
				fo.UUID = sha1Hex(fo.Path)
			}
			// The sandbox keeps the folder's path only in its id.
			info["v"], info["ext"], by = 0, true, ""
		}
		if err := insert(fo.UUID, "folder", fo.Title, "", "", 0, info, by); err != nil {
			return err
		}
	}
	for _, tr := range f.Tracks {
		info := map[string]any{
			"parent": tr.Parent, "type": "", "codec": "-", "duration": tr.DurationMS,
			"filesize": len(tr.Audio),
		}
		for k, v := range map[string]string{"title": tr.Title, "artist": tr.Artist, "album": tr.Album} {
			if v != "" {
				info[k] = v
			}
		}
		by := OwnerID
		if tr.External {
			if tr.UUID == "" {
				tr.UUID = sha1Hex(tr.Path)
			}
			info["path"], info["filename"], info["ext"], by = tr.Path, filepath.Base(tr.Path), true, ""
			p := filepath.Join(l.External, filepath.FromSlash(tr.Path))
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				return err
			}
			if err := os.WriteFile(p, tr.Audio, 0o600); err != nil {
				return err
			}
		} else {
			sum := sha256.Sum256(tr.Audio)
			name := hex.EncodeToString(sum[:])
			info["path"] = name
			if err := os.WriteFile(filepath.Join(l.DataDir, "store", f.BotID, name), tr.Audio, 0o600); err != nil {
				return err
			}
		}
		if tr.SFX {
			info["sfx"] = true
		}
		if tr.Volume != 0 {
			info["volume"] = tr.Volume
		}
		for k, v := range tr.Extra {
			info[k] = v
		}
		if err := insert(tr.UUID, "file", tr.Title, tr.Artist, tr.Album, tr.Playcount, info, by); err != nil {
			return err
		}
	}
	for _, u := range f.URLs {
		info := map[string]any{"parent": u.Parent, "type": "url", "path": u.URL, "filename": u.URL, "title": u.Title}
		if err := insert(u.UUID, "url", u.Title, "", "", 0, info, OwnerID); err != nil {
			return err
		}
	}
	for _, p := range f.Playlists {
		var source any
		if p.Source != "" {
			source = p.Source
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO playlists (uuid, name, created, createdby, source)
			VALUES (?, ?, ?, ?, ?)`, p.UUID, p.Name, created, OwnerID, source); err != nil {
			return err
		}
		for i, e := range p.Entries {
			if _, err := tx.ExecContext(ctx, `INSERT INTO playlists_files (playlist, file, url, position)
				VALUES (?, ?, ?, ?)`, p.UUID, e, "track://"+e, i); err != nil {
				return err
			}
		}
	}
	return nil
}

func sha1Hex(s string) string {
	// SinusBot's id scheme for external entries, not a security use.
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Clip returns a short mono 16-bit WAV file: a sine tone whose pitch
// depends on n, so clips with different n have different bytes.
func Clip(n int) []byte {
	const rate, samples = 8000, 4000 // half a second
	data := make([]byte, samples*2)
	freq := 220 + 20*float64(n)
	for i := range samples {
		v := int16(8000 * math.Sin(2*math.Pi*freq*float64(i)/rate))
		binary.LittleEndian.PutUint16(data[2*i:], uint16(v))
	}
	var b []byte
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(36+len(data)))
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1) // PCM
	b = binary.LittleEndian.AppendUint16(b, 1) // mono
	b = binary.LittleEndian.AppendUint32(b, rate)
	b = binary.LittleEndian.AppendUint32(b, rate*2)
	b = binary.LittleEndian.AppendUint16(b, 2)
	b = binary.LittleEndian.AppendUint16(b, 16)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(data)))
	return append(b, data...)
}
