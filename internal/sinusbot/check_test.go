package sinusbot_test

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/sinusbot"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot/sinusbottest"
)

func TestCheckReportsAMatchingDatabase(t *testing.T) {
	layout := writeSample(t)

	report, err := sinusbot.Check(t.Context(), layout.DataDir, layout.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if report.Backend != "sqlite" {
		t.Errorf("Backend = %q, want sqlite", report.Backend)
	}
	if report.BotID != sinusbottest.BotID {
		t.Errorf("BotID = %q, want %q", report.BotID, sinusbottest.BotID)
	}
	if report.UserVersion != 8 {
		t.Errorf("UserVersion = %d, want 8", report.UserVersion)
	}
	// The sample has the sandbox Library's shape: 4 folders, 10 Tracks and
	// 2 URL entries; 3 Playlists with 7 entries; one admin and one Instance.
	want := map[string]int{
		"storage_files": 16, "playlists": 3, "playlists_files": 7, "users": 1,
		"instances": 1, "files": 0, "rules": 0, "licenses": 0, "scriptdata": 0,
		"clientcache": 0,
	}
	if got := rowCounts(report.Tables); !maps.Equal(got, want) {
		t.Errorf("tables = %v, want %v", got, want)
	}
	if got := rowCounts(report.GlobalTables); !maps.Equal(got, map[string]int{"bots": 1}) {
		t.Errorf("global tables = %v, want bots with 1 row", got)
	}
	if len(report.Drift) != 0 {
		t.Errorf("Drift = %q, want none", report.Drift)
	}
}

func TestCheckFlagsDriftFromTheObservedSchema(t *testing.T) {
	layout := writeSample(t)
	alter(t, layout.BotDB,
		"PRAGMA user_version = 9",
		"ALTER TABLE storage_files ADD COLUMN genre STRING",
		"DROP TABLE licenses",
		"CREATE TABLE tags (uuid STRING)",
		"ALTER TABLE playlists_files RENAME COLUMN position TO pos",
	)

	report, err := sinusbot.Check(t.Context(), layout.DataDir, layout.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"user_version is 9, not 8",
		"unexpected table tags",
		"table licenses is missing",
		"table playlists_files: column position is missing",
		"table playlists_files: unexpected column pos INTEGER",
		"table storage_files: unexpected column genre STRING",
	}
	if !slices.Equal(sorted(report.Drift), sorted(want)) {
		t.Errorf("Drift =\n%s\nwant\n%s", strings.Join(report.Drift, "\n"), strings.Join(want, "\n"))
	}
}

func TestCheckFlagsAChangedColumnType(t *testing.T) {
	layout := writeSample(t)
	alter(t, layout.BotDB,
		"DROP TABLE rules",
		"CREATE TABLE rules (uuid STRING, instance INTEGER, data STRING)",
	)

	report, err := sinusbot.Check(t.Context(), layout.DataDir, layout.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"table rules: column instance is INTEGER, not STRING"}
	if !slices.Equal(report.Drift, want) {
		t.Errorf("Drift = %q, want %q", report.Drift, want)
	}
}

func TestCheckFlagsDriftInGlobalSqlite(t *testing.T) {
	layout := writeSample(t)
	alter(t, filepath.Join(layout.DataDir, "db", "global.sqlite"), "ALTER TABLE bots ADD COLUMN owner STRING")

	report, err := sinusbot.Check(t.Context(), layout.DataDir, layout.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"global.sqlite: table bots: unexpected column owner STRING"}
	if !slices.Equal(report.Drift, want) {
		t.Errorf("Drift = %q, want %q", report.Drift, want)
	}
}

func TestCheckFlagsALegacyLibrary(t *testing.T) {
	layout := writeSample(t)
	alter(t, layout.BotDB,
		`INSERT INTO files (uuid, artist, title, album, trackinfo, created, createdby)
		 VALUES ('x', '', 'Old', '', '{}', '', '')`,
	)

	report, err := sinusbot.Check(t.Context(), layout.DataDir, layout.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Drift) != 1 || !strings.Contains(report.Drift[0], "legacy files table has 1 rows") {
		t.Errorf("Drift = %q, want the legacy files table flagged", report.Drift)
	}
}

func TestCheckFlagsADatabaseBackendInTheConfig(t *testing.T) {
	layout := writeSample(t)
	appendFile(t, layout.ConfigPath, "\n[MySQL]\n  Host = \"db\"\n")

	report, err := sinusbot.Check(t.Context(), layout.DataDir, layout.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Drift) != 1 || !strings.Contains(report.Drift[0], "[MySQL]") {
		t.Errorf("Drift = %q, want the [MySQL] section flagged", report.Drift)
	}
}

func TestCheckReadsTheExternalFolderFromTheConfig(t *testing.T) {
	f := sinusbottest.Sample()
	f.ExternalFileBase = "/external/"
	layout, err := sinusbottest.Write(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}

	report, err := sinusbot.Check(t.Context(), layout.DataDir, layout.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if report.ExternalFileBase != "/external/" {
		t.Errorf("ExternalFileBase = %q, want /external/", report.ExternalFileBase)
	}
}

func TestCheckFailsWithoutABotDatabase(t *testing.T) {
	layout := writeSample(t)
	if err := os.Remove(layout.BotDB); err != nil {
		t.Fatal(err)
	}

	_, err := sinusbot.Check(t.Context(), layout.DataDir, layout.ConfigPath)
	if err == nil || !strings.Contains(err.Error(), "MySQL") {
		t.Errorf("err = %v, want one that suggests a MySQL backend", err)
	}
}

func TestCheckFailsWithSeveralBots(t *testing.T) {
	layout := writeSample(t)
	other := filepath.Join(filepath.Dir(layout.BotDB), "11111111-2222-4333-8444-555555555555.sqlite")
	b, err := os.ReadFile(layout.BotDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, b, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err = sinusbot.Check(t.Context(), layout.DataDir, layout.ConfigPath)
	if err == nil || !strings.Contains(err.Error(), "2 bot databases") {
		t.Errorf("err = %v, want one about 2 bot databases", err)
	}
}

func TestCheckNeverWritesToTheSource(t *testing.T) {
	layout := writeSample(t)
	before := snapshot(t, layout.Root)
	// A read-only tree makes an attempt to write fail loudly; the snapshot
	// catches what could still be written, as root for example.
	chmodTree(t, layout.Root, true)
	t.Cleanup(func() { chmodTree(t, layout.Root, false) })

	report, err := sinusbot.Check(t.Context(), layout.DataDir, layout.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := report.WriteText(io.Discard); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, layout.Root); !maps.Equal(before, after) {
		t.Errorf("the source changed:\nbefore %v\nafter  %v", before, after)
	}
}

func TestReportPrintsBackendVersionTablesAndDrift(t *testing.T) {
	r := sinusbot.Report{
		Backend: "sqlite", DataDir: "/copy/data", BotID: "b0t", UserVersion: 7,
		Tables: []sinusbot.Table{{Name: "storage_files", Rows: 16}, {Name: "playlists", Rows: 3}},
		Drift:  []string{"user_version is 7, not 8"},
	}
	var b strings.Builder
	if err := r.WriteText(&b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Backend:          sqlite",
		"user_version:     7 (observed: 8)",
		"storage_files 16 rows",
		"playlists     3 rows",
		"Drift from the observed v8 schema (1):\n  - user_version is 7, not 8",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, b.String())
		}
	}
}

func TestReportSaysWhenTheSchemaMatches(t *testing.T) {
	var b strings.Builder
	if err := (sinusbot.Report{Backend: "sqlite", UserVersion: 8}).WriteText(&b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "Schema matches the observed v8 schema.") {
		t.Errorf("output doesn't say the schema matches:\n%s", b.String())
	}
}

func writeSample(t *testing.T) sinusbottest.Layout {
	t.Helper()
	layout, err := sinusbottest.Write(filepath.Join(t.TempDir(), "sinusbot"), sinusbottest.Sample())
	if err != nil {
		t.Fatal(err)
	}
	return layout
}

func rowCounts(tables []sinusbot.Table) map[string]int {
	m := map[string]int{}
	for _, tb := range tables {
		m[tb.Name] = tb.Rows
	}
	return m
}

func alter(t *testing.T, path string, stmts ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.ExecContext(t.Context(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func appendFile(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

// snapshot maps every path below root to its mode, size, modification
// time and content hash.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		entry := fmt.Sprintf("%v %d %d", fi.Mode().Type(), fi.Size(), fi.ModTime().UnixNano())
		if fi.Mode().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			entry += fmt.Sprintf(" %x", sha256.Sum256(b))
		}
		m[path] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func chmodTree(t *testing.T, root string, readOnly bool) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		if d.IsDir() {
			mode = 0o755
		}
		if readOnly {
			mode &^= 0o222
		}
		return os.Chmod(path, mode)
	})
	if err != nil {
		t.Fatal(err)
	}
}
