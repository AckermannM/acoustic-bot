package ytdlp

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrNoCookies refuses saving cookies with nothing in them.
var ErrNoCookies = errors.New("paste the cookies, in the Netscape cookies.txt format")

// Cookies are the YouTube cookies an Owner may give yt-dlp (PRD 3.1): an
// optional Host setting, off by default, meant for a throwaway account,
// which can be banned. They are kept in a file of their own on the data
// volume, never in the database, so no backup of the database holds them.
// The zero value, with no Path, has none.
type Cookies struct {
	// Path is the file they are kept in.
	Path string
}

// Set reports whether cookies are saved.
func (c Cookies) Set() bool {
	if c.Path == "" {
		return false
	}
	info, err := os.Stat(c.Path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// Save saves text, cookies in the Netscape cookies.txt format, for every
// later yt-dlp run.
func (c Cookies) Save(text string) error {
	if strings.TrimSpace(text) == "" {
		return ErrNoCookies
	}
	if c.Path == "" {
		return errors.New("this Host keeps no yt-dlp cookies")
	}
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(c.Path), ".cookies-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), c.Path)
}

// Clear deletes the saved cookies, if any.
func (c Cookies) Clear() error {
	if c.Path == "" {
		return nil
	}
	if err := os.Remove(c.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// copy writes the saved cookies to a temporary file for one run, since
// yt-dlp writes its cookie file back, and returns it and how to remove
// it; "" if none are saved.
func (c Cookies) copy() (string, func(), error) {
	if c.Path == "" {
		return "", func() {}, nil
	}
	b, err := os.ReadFile(c.Path)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(b) == 0) {
		return "", func() {}, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("read the yt-dlp cookies: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(c.Path), ".run-cookies-*")
	if err != nil {
		return "", nil, err
	}
	remove := func() { os.Remove(f.Name()) }
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		remove()
		return "", nil, err
	}
	return f.Name(), remove, nil
}
