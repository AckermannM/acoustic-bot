package streams_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/streams"
)

func openCache(t *testing.T) (*streams.Cache, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "stream-cache")
	c, err := streams.OpenCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c, dir
}

func put(t *testing.T, c *streams.Cache, link, content string) string {
	t.Helper()
	path, err := c.Put(link, func(tmp string) error { return os.WriteFile(tmp, []byte(content), 0o600) })
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func age(t *testing.T, path string, by time.Duration) {
	t.Helper()
	at := time.Now().Add(-by)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestTheCacheKeepsALinksAudioUntilPruned(t *testing.T) {
	c, dir := openCache(t)
	if _, ok := c.Path("https://www.youtube.com/watch?v=a"); ok {
		t.Fatal("an empty cache has a file")
	}
	path := put(t, c, "https://www.youtube.com/watch?v=a", "audio")
	got, ok := c.Path("https://www.youtube.com/watch?v=a")
	if !ok || got != path {
		t.Fatalf("Path = %q, %v; want %q", got, ok, path)
	}
	if b, _ := os.ReadFile(got); string(b) != "audio" {
		t.Errorf("cached %q", b)
	}
	if !strings.HasPrefix(path, dir+string(filepath.Separator)) {
		t.Errorf("cached at %s, outside %s", path, dir)
	}
	if _, ok := c.Path("https://www.youtube.com/watch?v=b"); ok {
		t.Error("another link is cached")
	}
}

func TestAFailedWriteLeavesNothingCached(t *testing.T) {
	c, dir := openCache(t)
	_, err := c.Put("https://x/a", func(tmp string) error {
		_ = os.WriteFile(tmp, []byte("half"), 0o600)
		return errors.New("dropped")
	})
	if err == nil {
		t.Fatal("Put succeeded")
	}
	if _, ok := c.Path("https://x/a"); ok {
		t.Error("a failed write is cached")
	}
	if n := countFiles(t, dir); n != 0 {
		t.Errorf("%d files left behind", n)
	}
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPruneDropsWhatIsOlderThanTheMaximumAge(t *testing.T) {
	c, _ := openCache(t)
	old := put(t, c, "https://x/old", "a")
	put(t, c, "https://x/new", "b")
	age(t, old, 8*24*time.Hour)

	if err := c.Prune(streams.Limits{MaxAge: 7 * 24 * time.Hour, MaxBytes: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Path("https://x/old"); ok {
		t.Error("an 8-day-old file survived a 7-day limit")
	}
	if _, ok := c.Path("https://x/new"); !ok {
		t.Error("a new file was pruned")
	}
}

func TestPruneDropsTheLeastRecentlyUsedUntilTheCacheFits(t *testing.T) {
	c, _ := openCache(t)
	a := put(t, c, "https://x/a", "1234")
	b := put(t, c, "https://x/b", "1234")
	cc := put(t, c, "https://x/c", "1234")
	age(t, a, 3*time.Hour)
	age(t, b, 2*time.Hour)
	age(t, cc, time.Hour)
	// Using a makes it the most recent.
	if _, ok := c.Path("https://x/a"); !ok {
		t.Fatal("a isn't cached")
	}

	if err := c.Prune(streams.Limits{MaxAge: 7 * 24 * time.Hour, MaxBytes: 8}); err != nil {
		t.Fatal(err)
	}
	for link, want := range map[string]bool{"https://x/a": true, "https://x/b": false, "https://x/c": true} {
		if _, ok := c.Path(link); ok != want {
			t.Errorf("%s cached = %v, want %v", link, ok, want)
		}
	}
}
