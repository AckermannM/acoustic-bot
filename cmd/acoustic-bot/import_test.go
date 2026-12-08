package main

import (
	"os"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/sinusbot/sinusbottest"
)

func TestImportSinusbotCheckPrintsTheReport(t *testing.T) {
	layout, err := sinusbottest.Write(t.TempDir(), sinusbottest.Sample())
	if err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	err = runImport(t.Context(), []string{"sinusbot", "--check", "--data", layout.DataDir, "--config", layout.ConfigPath}, &out)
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
	err = runImport(t.Context(), []string{"sinusbot", "--check", "--data", layout.DataDir, "--config", layout.ConfigPath}, &out)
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
		err := runImport(t.Context(), args, &strings.Builder{})
		if err == nil || !strings.Contains(err.Error(), "--data and --config") {
			t.Errorf("%q: err = %v, want one naming --data and --config", args, err)
		}
	}
}

func TestImportNeedsAKnownSource(t *testing.T) {
	err := runImport(t.Context(), []string{"spotify"}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "sinusbot") {
		t.Errorf("err = %v, want one naming sinusbot", err)
	}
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

func TestImportSinusbotWithoutCheckIsNotBuiltYet(t *testing.T) {
	err := runImport(t.Context(), []string{"sinusbot", "--data", "d", "--config", "c.ini"}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "--check") {
		t.Errorf("err = %v, want one pointing at --check", err)
	}
}
