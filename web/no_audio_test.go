package web

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Audio leaves acoustic-bot only into voice channels (PRD 3.1): the web UI
// neither plays audio nor offers it for download.
func TestTheWebUIHasNoAudioPlaybackOrDownload(t *testing.T) {
	forbidden := regexp.MustCompile(`(?i)<audio\b|<video\b|new Audio\(|\bdownload\s*=|\.download\s*=|createObjectURL`)
	src := os.DirFS("src")
	found := 0
	err := fs.WalkDir(src, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".svelte") && !strings.HasSuffix(path, ".ts") {
			return nil
		}
		found++
		b, err := fs.ReadFile(src, path)
		if err != nil {
			return err
		}
		if m := forbidden.Find(b); m != nil {
			t.Errorf("%s contains %q", path, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("found no web UI sources")
	}
}
