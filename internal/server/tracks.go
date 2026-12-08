package server

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AckermannM/acoustic-bot/internal/access"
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
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album"`
	DurationMs int64  `json:"durationMs"`
	// FolderID is the folder it is in, null at the top of the Library.
	FolderID *int64 `json:"folderId"`
	// HasCover says whether /tracks/{id}/cover has its cover art.
	HasCover bool `json:"hasCover"`
	// AddedBy is who added it, null once that User is gone.
	AddedBy   *userRef  `json:"addedBy"`
	CreatedAt time.Time `json:"createdAt"`
	PlayCount int64     `json:"playCount"`
}

// userRef names a User.
type userRef struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

func newTrackInfo(t store.Track) trackInfo {
	info := trackInfo{
		ID:         t.ID,
		Title:      t.Title,
		Artist:     t.Artist,
		Album:      t.Album,
		DurationMs: t.Duration.Milliseconds(),
		FolderID:   idOrNull(t.Folder),
		HasCover:   t.HasCover,
		CreatedAt:  t.CreatedAt,
		PlayCount:  t.PlayCount,
	}
	if t.AddedBy != 0 {
		info.AddedBy = &userRef{ID: t.AddedBy, Username: t.AddedByName}
	}
	return info
}

// uploaded is one uploaded file's outcome: the Track it added or, for a
// duplicate, the Track already on its blob in that folder.
type uploaded struct {
	trackInfo
	Duplicate bool `json:"duplicate"`
}

// listTracks returns every Track.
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
// field "file"), into the folder ?folder= names or at the top of the
// Library. Each file is stored as a blob named by its hash; its tags, or
// else its file name, become the Track's metadata. A file whose blob
// already has a Track in that folder adds nothing and is answered as a
// duplicate naming that Track. A file without audio is refused with 415,
// along with the files after it. The answer is 201 if any Track was added,
// else 200.
func (a *api) uploadTracks(w http.ResponseWriter, r *http.Request, c *caller) {
	var folder int64
	if q := r.URL.Query().Get("folder"); q != "" {
		id, err := strconv.ParseInt(q, 10, 64)
		if err != nil {
			writeError(w, http.StatusNotFound, "No such folder.")
			return
		}
		f, ok := a.folder(w, r, id)
		if !ok {
			return
		}
		folder = f.ID
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "Send the files as multipart/form-data in the field \"file\".")
		return
	}
	out := []uploaded{}
	status := http.StatusOK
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
		t, duplicate, ok := a.addTrack(w, r, c, folder, part)
		part.Close()
		if !ok {
			return
		}
		if !duplicate {
			status = http.StatusCreated
		}
		out = append(out, uploaded{trackInfo: newTrackInfo(t), Duplicate: duplicate})
	}
	if len(out) == 0 {
		writeError(w, http.StatusBadRequest, "Send at least one file in the field \"file\".")
		return
	}
	writeJSON(w, status, out)
}

// addTrack stores one uploaded file and adds its Track, or returns the
// Track already on its blob in folder as a duplicate, or answers with what
// went wrong.
func (a *api) addTrack(w http.ResponseWriter, r *http.Request, c *caller, folder int64, part *multipart.Part) (t store.Track, duplicate, ok bool) {
	name := baseName(part.FileName())
	staged, err := a.o.Blobs.Stage(part)
	if err != nil {
		uploadError(w, r, err)
		return store.Track{}, false, false
	}
	info, err := a.o.Probe(r.Context(), staged.Path)
	if errors.Is(err, audio.ErrNotAudio) {
		staged.Discard()
		writeError(w, http.StatusUnsupportedMediaType, fmt.Sprintf("%q isn't an audio file.", name))
		return store.Track{}, false, false
	}
	if err != nil {
		staged.Discard()
		internalError(w, r, "probe upload", err)
		return store.Track{}, false, false
	}
	meta := store.TrackMeta{
		Title:    tag(info.Title),
		Artist:   tag(info.Artist),
		Album:    tag(info.Album),
		Duration: info.Duration,
		HasCover: info.HasCover,
	}
	if meta.Title == "" {
		meta.Title = tag(strings.TrimSuffix(name, filepath.Ext(name)))
	}
	if meta.Title == "" {
		meta.Title = "Untitled"
	}
	// A delete mustn't remove the blob between its commit and the
	// Track that uses it, and two uploads of one file into one folder
	// mustn't both find no duplicate.
	a.blobMu.Lock()
	defer a.blobMu.Unlock()
	t, err = a.o.Store.TrackOnBlobIn(r.Context(), staged.Hash, folder)
	if err == nil {
		staged.Discard()
		return t, true, true
	}
	if !errors.Is(err, store.ErrNotFound) {
		staged.Discard()
		internalError(w, r, "look up duplicate", err)
		return store.Track{}, false, false
	}
	if err := staged.Commit(); err != nil {
		staged.Discard()
		internalError(w, r, "store upload", err)
		return store.Track{}, false, false
	}
	t, err = a.o.Store.CreateTrack(r.Context(), staged.Hash, folder, meta, c.user.ID, time.Now())
	if errors.Is(err, store.ErrNotFound) {
		// The folder was deleted since the upload began.
		writeError(w, http.StatusNotFound, "No such folder.")
		return store.Track{}, false, false
	}
	if err != nil {
		internalError(w, r, "create Track", err)
		return store.Track{}, false, false
	}
	return t, false, true
}

// baseName returns an uploaded file's name without any directory.
func baseName(name string) string {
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

// trackFromPath returns the Track the path's {id} names, or answers 404.
func (a *api) trackFromPath(w http.ResponseWriter, r *http.Request) (store.Track, bool) {
	id, ok := pathID(w, r, "No such Track.")
	if !ok {
		return store.Track{}, false
	}
	t, err := a.o.Store.Track(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Track.")
		return store.Track{}, false
	}
	if err != nil {
		internalError(w, r, "look up Track", err)
		return store.Track{}, false
	}
	return t, true
}

// mayChange reports whether the caller may change t with the "own" or the
// "any" Permission.
func mayChange(c *caller, t store.Track, own, anyTrack access.Permission) bool {
	return c.perms.Has(anyTrack) || (c.perms.Has(own) && t.AddedBy != 0 && t.AddedBy == c.user.ID)
}

type trackEdit struct {
	Title    *string    `json:"title"`
	Artist   *string    `json:"artist"`
	Album    *string    `json:"album"`
	FolderID optionalID `json:"folderId"`
}

// editTrack changes a Track's metadata (edit own or any), moves it to
// another folder (organise folders), or both. Edits go to the database;
// the blob stays as it was uploaded.
func (a *api) editTrack(w http.ResponseWriter, r *http.Request, c *caller) {
	t, ok := a.trackFromPath(w, r)
	if !ok {
		return
	}
	var e trackEdit
	if !readJSON(w, r, &e, "Send a JSON object with title, artist, album or folderId.") {
		return
	}
	retag := e.Title != nil || e.Artist != nil || e.Album != nil
	if retag && !mayChange(c, t, access.LibraryEditOwn, access.LibraryEditAny) {
		writeError(w, http.StatusForbidden, "You may edit only Tracks you added.")
		return
	}
	if e.FolderID.set && !c.perms.Has(access.LibraryFolders) {
		writeError(w, http.StatusForbidden, "You lack the Permission "+string(access.LibraryFolders)+".")
		return
	}
	tags := store.TrackTags{Title: t.Title, Artist: t.Artist, Album: t.Album}
	for _, f := range []struct {
		in   *string
		out  *string
		name string
		req  bool
	}{
		{e.Title, &tags.Title, "title", true},
		{e.Artist, &tags.Artist, "artist", false},
		{e.Album, &tags.Album, "album", false},
	} {
		if f.in == nil {
			continue
		}
		v, ok := cleanName(*f.in)
		if !ok && (f.req || v != "") {
			least := 0
			if f.req {
				least = 1
			}
			writeError(w, http.StatusBadRequest, fmt.Sprintf("A Track's %s is %d to %d characters.", f.name, least, maxNameRunes))
			return
		}
		*f.out = v
	}
	if retag {
		if err := a.o.Store.SetTrackTags(r.Context(), t.ID, tags); err != nil {
			trackGone(w, r, err)
			return
		}
		a.o.Instances.RenameTrack(t.ID, tags.Title, tags.Artist)
	}
	if e.FolderID.set {
		err := a.o.Store.MoveTrack(r.Context(), t.ID, e.FolderID.id)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "No such folder.")
			return
		}
		if err != nil {
			internalError(w, r, "move Track", err)
			return
		}
	}
	t, ok = a.trackFromPath(w, r)
	if !ok {
		return
	}
	slog.InfoContext(r.Context(), "Track edited", "track_id", t.ID, "by", c.user.ID)
	writeJSON(w, http.StatusOK, newTrackInfo(t))
}

// deleteTrack removes a Track (delete own or any), and its blob once no
// Track uses it.
func (a *api) deleteTrack(w http.ResponseWriter, r *http.Request, c *caller) {
	t, ok := a.trackFromPath(w, r)
	if !ok {
		return
	}
	if !mayChange(c, t, access.LibraryDeleteOwn, access.LibraryDeleteAny) {
		writeError(w, http.StatusForbidden, "You may delete only Tracks you added.")
		return
	}
	a.blobMu.Lock()
	defer a.blobMu.Unlock()
	blob, used, err := a.o.Store.DeleteTrack(r.Context(), t.ID)
	if err != nil {
		trackGone(w, r, err)
		return
	}
	a.o.Instances.ForgetTrack(t.ID)
	if !used {
		if err := a.o.Blobs.Remove(blob); err != nil {
			// The Track is gone either way; the blob is only wasted space.
			slog.ErrorContext(r.Context(), "remove a blob no Track uses", "blob", blob, "err", err)
		}
	}
	slog.InfoContext(r.Context(), "Track deleted", "track_id", t.ID, "by", c.user.ID)
	w.WriteHeader(http.StatusNoContent)
}

// trackGone answers for an error changing a Track: 404 when it is gone.
func trackGone(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Track.")
		return
	}
	internalError(w, r, "change Track", err)
}

// coverMaxAge is how long browsers keep cover art. A Track's blob never
// changes, so neither does its cover art.
const coverMaxAge = 7 * 24 * time.Hour

// trackCover returns the cover art in a Track's blob. Only images are
// served, never what else a file may hold.
func (a *api) trackCover(w http.ResponseWriter, r *http.Request, _ *caller) {
	t, ok := a.trackFromPath(w, r)
	if !ok {
		return
	}
	if !t.HasCover {
		writeError(w, http.StatusNotFound, "This Track has no cover art.")
		return
	}
	etag := `"` + t.Blob + `"`
	w.Header().Set("Cache-Control", fmt.Sprintf("private, max-age=%d", int(coverMaxAge.Seconds())))
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	path, err := a.o.Blobs.Path(t.Blob)
	if err != nil {
		internalError(w, r, "find the Track's audio", err)
		return
	}
	img, err := a.o.Cover(r.Context(), path)
	if errors.Is(err, audio.ErrNoCover) {
		writeError(w, http.StatusNotFound, "This Track has no cover art.")
		return
	}
	if err != nil {
		internalError(w, r, "read cover art", err)
		return
	}
	ct := http.DetectContentType(img)
	if !strings.HasPrefix(ct, "image/") {
		writeError(w, http.StatusNotFound, "This Track has no cover art.")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(img)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(img)
}
