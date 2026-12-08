package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot/sinusbottest"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestImportSinusbotCheckPrintsTheReport(t *testing.T) {
	layout, err := sinusbottest.Write(t.TempDir(), sinusbottest.Sample())
	if err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	err = runImport(t.Context(), testEnv(t, ""), []string{"sinusbot", "--check", "--data", layout.DataDir, "--config", layout.ConfigPath}, &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Backend:          sqlite",
		"user_version:     8",
		"storage_files   16 rows",
		"Schema matches the observed v8 schema.",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestImportSinusbotCheckFailsOnDrift(t *testing.T) {
	layout, err := sinusbottest.Write(t.TempDir(), sinusbottest.Fixture{})
	if err != nil {
		t.Fatal(err)
	}
	appendLine(t, layout.ConfigPath, "[MySQL]")

	var out strings.Builder
	err = runImport(t.Context(), testEnv(t, ""), []string{"sinusbot", "--check", "--data", layout.DataDir, "--config", layout.ConfigPath}, &out)
	if err == nil || !strings.Contains(err.Error(), "drift") {
		t.Errorf("err = %v, want one about drift", err)
	}
	if !strings.Contains(out.String(), "[MySQL]") {
		t.Errorf("output doesn't list the drift:\n%s", out.String())
	}
}

func TestImportSinusbotNeedsDataAndConfig(t *testing.T) {
	for _, args := range [][]string{
		{"sinusbot", "--check", "--config", "c.ini"},
		{"sinusbot", "--check", "--data", "d"},
	} {
		err := runImport(t.Context(), testEnv(t, ""), args, &strings.Builder{})
		if err == nil || !strings.Contains(err.Error(), "--data and --config") {
			t.Errorf("%q: err = %v, want one naming --data and --config", args, err)
		}
	}
}

func TestImportNeedsAKnownSource(t *testing.T) {
	err := runImport(t.Context(), testEnv(t, ""), []string{"spotify"}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "sinusbot") {
		t.Errorf("err = %v, want one naming sinusbot", err)
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func appendLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("\n" + line + "\n"); err != nil {
		t.Fatal(err)
	}
}

// testEnv is a Host whose data directory is hostDir, or a fresh one for
// "", and whose ffprobe sees every file as untagged audio.
func testEnv(t *testing.T, hostDir string) importEnv {
	t.Helper()
	if hostDir == "" {
		hostDir = t.TempDir()
	}
	return importEnv{
		lookup: func(name string) (string, bool) {
			if name == "ACOUSTIC_BOT_DATA_DIR" {
				return hostDir, true
			}
			return "", false
		},
		probe: func(context.Context, string) (audio.Info, error) {
			return audio.Info{Duration: 500 * time.Millisecond}, nil
		},
	}
}

// hostWithOwners is a Host data directory with these Owners.
func hostWithOwners(t *testing.T, owners ...string) string {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, name := range owners {
		if i == 0 {
			_, err = db.CreateFirstOwner(t.Context(), name, "hash", time.Now())
		} else {
			var u store.User
			if u, err = db.CreateUser(t.Context(), name, "hash", time.Now()); err == nil {
				err = db.SetOwner(t.Context(), u.ID, true)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func importArgs(layout sinusbottest.Layout, extra ...string) []string {
	return append([]string{"sinusbot", "--data", layout.DataDir, "--config", layout.ConfigPath}, extra...)
}

func TestImportSinusbotImportsAndWritesTheReport(t *testing.T) {
	layout, err := sinusbottest.Write(t.TempDir(), sinusbottest.Sample())
	if err != nil {
		t.Fatal(err)
	}
	host := hostWithOwners(t, "alice")

	var out strings.Builder
	if err := runImport(t.Context(), testEnv(t, host), importArgs(layout), &out); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"Folders: 4 added", "Tracks: 10 added", "Stations: 1 added", "Playlists: 3 added",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ", "Report:"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	reports, err := filepath.Glob(filepath.Join(host, sinusbot.ReportsDir, "sinusbot-*"))
	if err != nil || len(reports) != 2 {
		t.Fatalf("reports = %q, %v; want a Markdown and a JSON one", reports, err)
	}
	var r sinusbot.ImportReport
	b, err := os.ReadFile(reports[0]) // .json sorts before .md
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &r); err != nil || r.Owner != "alice" || r.Counts["track"]["added"] != 10 {
		t.Errorf("JSON report: %v, owner %q, counts %v", err, r.Owner, r.Counts)
	}
	db, err := store.Open(t.Context(), host)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if tracks, _ := db.Tracks(t.Context()); len(tracks) != 10 {
		t.Errorf("%d Tracks imported, want 10", len(tracks))
	}
	if _, err := os.Stat(filepath.Join(host, "blobs", sha256Hex(sinusbottest.Clip(1)))); err != nil {
		t.Errorf("blob not in the Host's blob store: %v", err)
	}
}

func TestImportSinusbotCopiesExternalFolderFilesWithExternal(t *testing.T) {
	f := sinusbottest.Fixture{
		ExternalFileBase: "/external/",
		Tracks:           []sinusbottest.Track{{External: true, Path: "ext.wav", Title: "Ext", Audio: sinusbottest.Clip(20)}},
	}
	layout, err := sinusbottest.Write(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	host := hostWithOwners(t, "alice")

	var out strings.Builder
	if err := runImport(t.Context(), testEnv(t, host), importArgs(layout), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "import it with --external") {
		t.Errorf("without --external, output:\n%s", out.String())
	}
	out.Reset()
	if err := runImport(t.Context(), testEnv(t, host), importArgs(layout, "--external", layout.External), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Tracks: 1 added") {
		t.Errorf("with --external, output:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(host, "blobs", sha256Hex(sinusbottest.Clip(20)))); err != nil {
		t.Errorf("the external file isn't in the Host's blob store: %v", err)
	}
}

func TestImportSinusbotDryRunChangesNothing(t *testing.T) {
	layout, err := sinusbottest.Write(t.TempDir(), sinusbottest.Sample())
	if err != nil {
		t.Fatal(err)
	}
	host := hostWithOwners(t, "alice")

	var out strings.Builder
	if err := runImport(t.Context(), testEnv(t, host), importArgs(layout, "--dry-run"), &out); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "dry run") || !strings.Contains(out.String(), "Tracks: 10 added") {
		t.Errorf("output:\n%s", out.String())
	}
	db, err := store.Open(t.Context(), host)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if tracks, _ := db.Tracks(t.Context()); len(tracks) != 0 {
		t.Errorf("%d Tracks after a dry run, want none", len(tracks))
	}
	if reports, _ := filepath.Glob(filepath.Join(host, sinusbot.ReportsDir, "*.json")); len(reports) != 1 {
		t.Errorf("reports = %q, want the dry run's", reports)
	}
}

func TestImportSinusbotPicksTheOwner(t *testing.T) {
	layout, err := sinusbottest.Write(t.TempDir(), sinusbottest.Fixture{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		owners []string
		args   []string
		want   string
	}{
		{"no Owner", nil, nil, "no Owner"},
		{"two Owners", []string{"alice", "bob"}, nil, "--owner"},
		{"not an Owner", []string{"alice"}, []string{"--owner", "carol"}, "carol"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := hostWithOwners(t, tc.owners...)
			err := runImport(t.Context(), testEnv(t, host), importArgs(layout, tc.args...), &strings.Builder{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one about %q", err, tc.want)
			}
		})
	}
	host := hostWithOwners(t, "alice", "bob")
	var out strings.Builder
	if err := runImport(t.Context(), testEnv(t, host), importArgs(layout, "--owner", "bob"), &out); err != nil {
		t.Fatal(err)
	}
}
