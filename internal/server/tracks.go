package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// maxUploadBytes bounds one upload request, all its files together.
const maxUploadBytes = 2 << 30

// maxTagRunes bounds a title, artist or album taken from a file.
const maxTagRunes = 255

// trackInfo is a Track as the API shows it: metadata only. No route
// returns a Track's audio (PRD 3.1).
type trackInfo struct {
	ID         int64     `json:"id"`
	Title      string    `json:"title"`
	Artist     string    `json:"artist"`
	Album      string    `json:"album"`
	DurationMs int64     `json:"durationMs"`
	CreatedAt  time.Time `json:"createdAt"`
}

func newTrackInfo(t store.Track) trackInfo {
	return trackInfo{
		ID:         t.ID,
		Title:      t.Title,
		Artist:     t.Artist,
		Album:      t.Album,
		DurationMs: t.Duration.Milliseconds(),
		CreatedAt:  t.CreatedAt,
	}
}

func (a *api) listTracks(w http.ResponseWriter, r *http.Request, _ *caller) {
	all, err := a.o.Store.Tracks(r.Context())
	if err != nil {
		internalError(w, r, "list Tracks", err)
		return
	}
	out := make([]trackInfo, 0, len(all))
	for _, t := range all {
		out = append(out, newTrackInfo(t))
	}
	writeJSON(w, http.StatusOK, out)
}

// uploadTracks adds a Track for each file in a multipart request (form
// field "file"). Each file is stored as a blob named by its hash; its tags,
// or else its file name, become the Track's metadata. A file without audio
// is refused, along with the files after it.
func (a *api) uploadTracks(w http.ResponseWriter, r *http.Request, c *caller) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "Send the files as multipart/form-data in the field \"file\".")
		return
	}
	created := []trackInfo{}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			uploadError(w, r, err)
			return
		}
		if part.FormName() != "file" || part.FileName() == "" {
			part.Close()
			continue
		}
		t, ok := a.addTrack(w, r, c, part)
		part.Close()
		if !ok {
			return
		}
		created = append(created, newTrackInfo(t))
	}
	if len(created) == 0 {
		writeError(w, http.StatusBadRequest, "Send at least one file in the field \"file\".")
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// addTrack stores one uploaded file and adds its Track, or answers with
// what went wrong.
func (a *api) addTrack(w http.ResponseWriter, r *http.Request, c *caller, part io.Reader) (store.Track, bool) {
	name := baseName(part)
	staged, err := a.o.Blobs.Stage(part)
	if err != nil {
		uploadError(w, r, err)
		return store.Track{}, false
	}
	info, err := a.o.Probe(r.Context(), staged.Path)
	if errors.Is(err, audio.ErrNotAudio) {
		staged.Discard()
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%q isn't an audio file.", name))
		return store.Track{}, false
	}
	if err != nil {
		staged.Discard()
		internalError(w, r, "probe upload", err)
		return store.Track{}, false
	}
	if err := staged.Commit(); err != nil {
		staged.Discard()
		internalError(w, r, "store upload", err)
		return store.Track{}, false
	}
	meta := store.TrackMeta{
		Title:    tag(info.Title),
		Artist:   tag(info.Artist),
		Album:    tag(info.Album),
		Duration: info.Duration,
	}
	if meta.Title == "" {
		meta.Title = tag(strings.TrimSuffix(name, filepath.Ext(name)))
	}
	if meta.Title == "" {
		meta.Title = "Untitled"
	}
	t, err := a.o.Store.CreateTrack(r.Context(), staged.Hash, meta, c.user.ID, time.Now())
	if err != nil {
		internalError(w, r, "create Track", err)
		return store.Track{}, false
	}
	return t, true
}

// baseName returns the file name a multipart part was sent with, without
// any directory.
func baseName(part io.Reader) string {
	p, ok := part.(interface{ FileName() string })
	if !ok {
		return ""
	}
	name := p.FileName()
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	return name
}

// tag cleans up a piece of metadata from a file: valid UTF-8, trimmed and
// not overly long.
func tag(s string) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, "�"))
	if utf8.RuneCountInString(s) > maxTagRunes {
		s = string([]rune(s)[:maxTagRunes])
	}
	return s
}

func uploadError(w http.ResponseWriter, r *http.Request, err error) {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("An upload is at most %d GiB.", maxUploadBytes>>30))
		return
	}
	if r.Context().Err() != nil {
		return
	}
	writeError(w, http.StatusBadRequest, "The upload broke off.")
}
