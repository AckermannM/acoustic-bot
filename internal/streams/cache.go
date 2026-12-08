package streams

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Limits bound the Stream cache: whatever was last used longer ago than
// MaxAge goes, and then the least recently used until it holds no more
// than MaxBytes (PRD 4.5).
type Limits struct {
	MaxAge   time.Duration
	MaxBytes int64
}

// DefaultLimits are the Host's until an Owner sets others: 7 days, 5 GB.
var DefaultLimits = Limits{MaxAge: 7 * 24 * time.Hour, MaxBytes: 5e9}

// Cache is the Stream cache: the audio of links played as Streams, kept
// outside the Library for a while so that playing one again, or saving it
// to the Library, needs no new download. Each file is named by the
// SHA-256 of its link; nothing else is on disk.
type Cache struct {
	dir string
	tmp string
}

// OpenCache opens the Stream cache in dir, creating it if need be, and
// clears what an interrupted download left behind.
func OpenCache(dir string) (*Cache, error) {
	c := &Cache{dir: dir, tmp: filepath.Join(dir, "partial")}
	if err := os.RemoveAll(c.tmp); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(c.tmp, 0o700); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Cache) path(link string) string {
	sum := sha256.Sum256([]byte(link))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:]))
}

// Path returns the file that holds link's audio, if the cache has it, and
// marks it used now.
func (c *Cache) Path(link string) (string, bool) {
	p := c.path(link)
	now := time.Now()
	if err := os.Chtimes(p, now, now); err != nil {
		return "", false
	}
	return p, true
}

// Put caches link's audio, which write writes into the file at the path
// it is given, and returns where it is cached. Nothing is cached if write
// fails.
func (c *Cache) Put(link string, write func(tmp string) error) (string, error) {
	f, err := os.CreateTemp(c.tmp, "download-")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	f.Close()
	// A failed write may leave the file, or a stray one beside it.
	defer os.Remove(tmp)
	if err := write(tmp); err != nil {
		return "", err
	}
	now := time.Now()
	if err := os.Chtimes(tmp, now, now); err != nil {
		return "", err
	}
	p := c.path(link)
	if err := os.Rename(tmp, p); err != nil {
		return "", err
	}
	return p, nil
}

// Prune deletes what l says must go. A file being played when it goes
// plays on: it is open.
func (c *Cache) Prune(l Limits) error {
	type file struct {
		path string
		used time.Time
		size int64
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return err
	}
	var files []file
	var total int64
	cutoff := time.Now().Add(-l.MaxAge)
	var errs []error
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		f := file{path: filepath.Join(c.dir, e.Name()), used: info.ModTime(), size: info.Size()}
		if f.used.Before(cutoff) {
			errs = append(errs, remove(f.path))
			continue
		}
		files = append(files, f)
		total += f.size
	}
	slices.SortFunc(files, func(a, b file) int { return cmp.Compare(a.used.UnixNano(), b.used.UnixNano()) })
	for _, f := range files {
		if total <= l.MaxBytes {
			break
		}
		errs = append(errs, remove(f.path))
		total -= f.size
	}
	return errors.Join(errs...)
}

func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
