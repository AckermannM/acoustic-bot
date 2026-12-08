//go:build sandbox

// Tests against the real snapshot of the sandbox SinusBot, which is
// gitignored (SinusBot's data isn't ours to publish), so they run only
// locally:
//
//	go test -tags sandbox ./internal/sinusbot/
//
// SINUSBOT_SNAPSHOT names the snapshot tarball; by default it is
// .sandbox/sinusbot-testlib/snapshots/data-20261206.tar.bz2 in the repo.

package sinusbot_test

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot/sinusbottest"
)

func TestSandboxSnapshotMatchesTheObservedSchema(t *testing.T) {
	dataDir, config := sandbox(t)
	before := snapshot(t, filepath.Dir(dataDir))
	chmodTree(t, filepath.Dir(dataDir), true)
	t.Cleanup(func() { chmodTree(t, filepath.Dir(dataDir), false) })

	report, err := sinusbot.Check(t.Context(), dataDir, config)
	if err != nil {
		t.Fatal(err)
	}
	if report.UserVersion != 8 || len(report.Drift) != 0 {
		t.Errorf("user_version %d, drift %q; want 8 and none", report.UserVersion, report.Drift)
	}
	want := map[string]int{
		"storage_files": 16, "playlists": 3, "playlists_files": 7, "users": 1,
		"instances": 1, "files": 0, "rules": 0, "licenses": 0, "scriptdata": 0,
		"clientcache": 0,
	}
	if got := rowCounts(report.Tables); !maps.Equal(got, want) {
		t.Errorf("tables = %v, want %v", got, want)
	}
	if after := snapshot(t, filepath.Dir(dataDir)); !maps.Equal(before, after) {
		t.Error("Check changed the snapshot")
	}
}

// The fixture builder's databases must have the real ones' tables,
// columns, declared types, defaults, keys and indexes.
func TestFixtureSchemaMatchesTheSandboxSnapshot(t *testing.T) {
	dataDir, _ := sandbox(t)
	layout, err := sinusbottest.Write(t.TempDir(), sinusbottest.Fixture{})
	if err != nil {
		t.Fatal(err)
	}
	real, err := filepath.Glob(filepath.Join(dataDir, "db", "*-*.sqlite"))
	if err != nil || len(real) != 1 {
		t.Fatalf("bot databases in the snapshot: %v, %v", real, err)
	}
	for _, pair := range [][2]string{
		{real[0], layout.BotDB},
		{filepath.Join(dataDir, "db", "global.sqlite"), filepath.Join(layout.DataDir, "db", "global.sqlite")},
	} {
		want, got := describe(t, pair[0]), describe(t, pair[1])
		if got != want {
			t.Errorf("%s: fixture schema\n%s\nwant\n%s", filepath.Base(pair[1]), got, want)
		}
	}
}

// The real snapshot imports in full, read-only, and with ffprobe its
// Vorbis and Opus Tracks get back the tags SinusBot never read.
func TestSandboxSnapshotImports(t *testing.T) {
	dataDir, config := sandbox(t)
	before := snapshot(t, filepath.Dir(dataDir))
	chmodTree(t, filepath.Dir(dataDir), true)
	t.Cleanup(func() { chmodTree(t, filepath.Dir(dataDir), false) })
	tg := newTarget(t)

	r, err := sinusbot.Import(t.Context(), sinusbot.ImportOptions{
		DataDir: dataDir, ConfigPath: config, Store: tg.db, Blobs: tg.blobs, Owner: tg.owner, Probe: audio.Probe,
	})
	if err != nil {
		t.Fatal(err)
	}

	if r.Counts["folder"]["added"] != 4 || r.Counts["track"]["added"] != 10 || len(r.RehashFailures) != 0 {
		t.Errorf("Counts = %v, re-hash failures %v; want 4 folders and 10 Tracks added, none failed", r.Counts, r.RehashFailures)
	}
	for _, title := range []string{"Tagged Vorbis", "Tagged Opus", "Tagged AAC", "Tagged FLAC"} {
		tg.track(t, title)
	}
	// The radio URL entry is a Station, the YouTube one a Stream, and
	// Playlist A leaves the Station out.
	if r.Counts["station"]["added"] != 1 || len(r.Streams) != 1 || r.Counts["playlist"]["added"] != 3 {
		t.Errorf("Counts = %v, Streams %v; want 1 Station, 1 Stream and 3 Playlists", r.Counts, r.Streams)
	}
	want := []string{
		"Empty Playlist: ",
		"Plälist mit Ümlauten ♫: , Tagged MP3, Tagged MP3", // the untitled, untagged unicode-name MP3 first
		"Test Playlist A: Tagged MP3, Tagged Vorbis, Tagged FLAC",
	}
	if got := tg.playlists(t); !slices.Equal(got, want) {
		t.Errorf("Playlists =\n%q\nwant\n%q", got, want)
	}
	if after := snapshot(t, filepath.Dir(dataDir)); !maps.Equal(before, after) {
		t.Error("Import changed the snapshot")
	}
}

// describe lists a database's user_version, tables with their columns
// (name, type, not null, default, primary key) and indexes with their
// columns, in name order.
func describe(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&immutable=1")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	var b strings.Builder
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(&b, "user_version %d\n", version)
	rows := query(ctx, t, db, `SELECT m.type, m.name, m.tbl_name,
			coalesce((SELECT group_concat(c.name || ' ' || c.type || ' ' || c."notnull" || ' ' ||
				coalesce(c.dflt_value, '-') || ' ' || c.pk, ', ') FROM pragma_table_info(m.name) c), ''),
			coalesce((SELECT group_concat(i.name, ', ') FROM pragma_index_info(m.name) i), '')
		FROM sqlite_master m WHERE m.name NOT LIKE 'sqlite_%' ORDER BY m.type, m.name`)
	for _, r := range rows {
		fmt.Fprintln(&b, strings.Join(r, " | "))
	}
	// Implicit indexes carry the UNIQUE and PRIMARY KEY constraints.
	rows = query(ctx, t, db, `SELECT m.name, l.origin, l."unique",
			(SELECT group_concat(i.name, ', ') FROM pragma_index_info(l.name) i)
		FROM sqlite_master m, pragma_index_list(m.name) l WHERE m.type = 'table' ORDER BY m.name, l.name`)
	for _, r := range rows {
		fmt.Fprintln(&b, "index on "+strings.Join(r, " | "))
	}
	return b.String()
}

func query(ctx context.Context, t *testing.T, db *sql.DB, q string) [][]string {
	t.Helper()
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		r := make([]string, len(cols))
		for i, v := range vals {
			r[i] = v.String
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// sandbox extracts the snapshot into a temporary directory and returns its
// data directory and a config.ini, or skips the test without a snapshot.
func sandbox(t *testing.T) (dataDir, config string) {
	t.Helper()
	path := os.Getenv("SINUSBOT_SNAPSHOT")
	if path == "" {
		path = filepath.Join("..", "..", ".sandbox", "sinusbot-testlib", "snapshots", "data-20261206.tar.bz2")
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("no sandbox snapshot at %s (set SINUSBOT_SNAPSHOT)", path)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	root := t.TempDir()
	if err := untar(bzip2.NewReader(f), root); err != nil {
		t.Fatalf("extract %s: %v", path, err)
	}
	config = filepath.Join(root, "config.ini")
	if err := os.WriteFile(config, []byte("DataDir = \"/data/\"\nExternalFileBase = \"/external/\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, "data"), config
}

func untar(r io.Reader, dir string) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(h.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("unsafe path %q", h.Name)
		}
		p := filepath.Join(dir, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o750); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				return err
			}
			out, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, tr)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
	}
}
