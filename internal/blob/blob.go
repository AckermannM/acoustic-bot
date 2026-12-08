// Package blob is the Library's opaque store of audio files (PRD 3.1). A
// blob is named by the SHA-256 of its content in hex, with no extension;
// titles, folders and every other piece of metadata live in the database.
// The store's directory holds nothing else: uploads are staged in a
// directory of their own and moved in once they are known to be audio.
package blob

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// Store is a directory of blobs.
type Store struct {
	dir     string
	staging string
	// mu is held by whoever adds a Track on a blob (from its commit until
	// the Track exists) and by whoever deletes Tracks and the blobs they
	// leave unused, so that no blob goes while a new Track takes it up.
	mu sync.Mutex
}

// Lock holds back every other Lock until Unlock: hold it from committing
// a blob until its Track exists, and while deleting Tracks and their
// blobs.
func (s *Store) Lock() { s.mu.Lock() }

// Unlock lets the next Lock go ahead.
func (s *Store) Unlock() { s.mu.Unlock() }

// Open opens the store in dir, staging uploads in staging, which must be
// on the same file system. It creates both if need be and removes uploads
// a crash left staged.
func Open(dir, staging string) (*Store, error) {
	for _, d := range []string{dir, staging} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return nil, fmt.Errorf("create blob directory: %w", err)
		}
	}
	left, err := os.ReadDir(staging)
	if err != nil {
		return nil, err
	}
	for _, e := range left {
		os.Remove(filepath.Join(staging, e.Name()))
	}
	return &Store{dir: dir, staging: staging}, nil
}

// Dir returns the store's directory.
func (s *Store) Dir() string { return s.dir }

var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ErrBadHash is a blob name that isn't a SHA-256 in lower-case hex.
var ErrBadHash = errors.New("not a SHA-256 blob name")

// Path returns the file of the blob with that hash.
func (s *Store) Path(hash string) (string, error) {
	if !hashPattern.MatchString(hash) {
		return "", ErrBadHash
	}
	return filepath.Join(s.dir, hash), nil
}

// Staged is an upload written to the staging directory, not in the store
// yet.
type Staged struct {
	s *Store
	// Path is the staged file, to inspect before Commit.
	Path string
	// Hash is the SHA-256 of its content in hex.
	Hash string
	Size int64
}

// Stage writes r to the staging directory, hashing it on the way.
func (s *Store) Stage(r io.Reader) (*Staged, error) {
	f, err := os.CreateTemp(s.staging, "upload-*")
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return nil, err
	}
	return &Staged{s: s, Path: f.Name(), Hash: hex.EncodeToString(h.Sum(nil)), Size: n}, nil
}

// Commit moves the upload into the store under its hash. Identical
// content is stored once: a blob that is there already stays as it is.
func (st *Staged) Commit() error {
	dst := filepath.Join(st.s.dir, st.Hash)
	if _, err := os.Stat(dst); err == nil {
		return os.Remove(st.Path)
	}
	if err := os.Chmod(st.Path, 0o640); err != nil {
		return err
	}
	return os.Rename(st.Path, dst)
}

// Discard removes the staged upload.
func (st *Staged) Discard() {
	os.Remove(st.Path)
}

// Remove deletes the blob with that hash; one that isn't there is no
// error.
func (s *Store) Remove(hash string) error {
	path, err := s.Path(hash)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
