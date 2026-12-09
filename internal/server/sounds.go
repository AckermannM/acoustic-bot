package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// listSoundsNeed is what listing the Sounds needs: play a Sound, on the
// Host or on any Instance, or manage Sounds, while the soundboard is on.
// The "sounds" event goes to the same callers.
var listSoundsNeed = anywhere(access.PlaySound, access.ManageSounds).when(feature.Soundboard)

// manageSoundsNeed is what adding, editing and deleting Sounds needs.
var manageSoundsNeed = requires(access.ManageSounds).when(feature.Soundboard)

// mayHearOfSounds reports whether c hears the "sounds" event: whether
// they may list the Sounds now, and for an app, whether it holds
// sounds:read.
func (a *api) mayHearOfSounds(ctx context.Context, c *caller) (bool, error) {
	if !c.app.Allows(access.ScopeSoundsRead) {
		return false, nil
	}
	on, err := a.features.On(ctx, feature.Soundboard)
	if err != nil || !on {
		return false, err
	}
	return a.allowedAnywhere(ctx, listSoundsNeed, c)
}

// soundInfo is a Sound as the API shows it.
type soundInfo struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	DurationMs int64  `json:"durationMs"`
	// Volume is its own volume in percent, null for the default.
	Volume *int `json:"volume"`
	// AddedBy is who added it, null once that User is gone.
	AddedBy   *userRef  `json:"addedBy"`
	CreatedAt time.Time `json:"createdAt"`
}

func newSoundInfo(s store.Sound) soundInfo {
	info := soundInfo{ID: s.ID, Name: s.Name, DurationMs: s.Duration.Milliseconds(), CreatedAt: s.CreatedAt}
	if s.Volume != 0 {
		v := s.Volume
		info.Volume = &v
	}
	if s.AddedBy != 0 {
		info.AddedBy = &userRef{ID: s.AddedBy, Username: s.AddedByName}
	}
	return info
}

// listSounds returns every Sound, by name.
func (a *api) listSounds(w http.ResponseWriter, r *http.Request, _ *caller) {
	sounds, err := a.o.Store.Sounds(r.Context())
	if err != nil {
		internalError(w, r, "list Sounds", err)
		return
	}
	out := make([]soundInfo, 0, len(sounds))
	for _, s := range sounds {
		out = append(out, newSoundInfo(s))
	}
	writeJSON(w, http.StatusOK, out)
}

// rejectedSound is an uploaded file that added no Sound, and why.
type rejectedSound struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// soundUpload is what an upload of Sounds did.
type soundUpload struct {
	Added    []soundInfo     `json:"added"`
	Rejected []rejectedSound `json:"rejected"`
}

// uploadSounds adds a Sound for each audio file in a multipart request
// (form field "file"), named after the file. A file that isn't audio, or
// is longer than the maximum Sound length, is rejected with a reason and
// the rest go on; nothing is cut. Audio is stored as a blob named by its
// hash, shared with any Track or Sound on it. The answer is 201 if any
// Sound was added, else 200.
func (a *api) uploadSounds(w http.ResponseWriter, r *http.Request, c *caller) {
	maxLen, err := a.o.Store.SoundMaxLength(r.Context())
	if err != nil {
		internalError(w, r, "look up the maximum Sound length", err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "Send the files as multipart/form-data in the field \"file\".")
		return
	}
	out := soundUpload{Added: []soundInfo{}, Rejected: []rejectedSound{}}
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
		file := baseName(part.FileName())
		s, reason, ok := a.addSound(w, r, c, file, part, maxLen)
		part.Close()
		if !ok {
			return
		}
		if reason != "" {
			out.Rejected = append(out.Rejected, rejectedSound{File: file, Reason: reason})
			continue
		}
		a.record(r, c.user, activity.SoundAdded, s.Name, "")
		out.Added = append(out.Added, newSoundInfo(s))
	}
	if len(out.Added)+len(out.Rejected) == 0 {
		writeError(w, http.StatusBadRequest, "Send at least one file in the field \"file\".")
		return
	}
	status := http.StatusOK
	if len(out.Added) > 0 {
		status = http.StatusCreated
	}
	writeJSON(w, status, out)
}

// addSound stores one uploaded file and adds its Sound, or gives the
// reason it is rejected, or answers with what went wrong.
func (a *api) addSound(w http.ResponseWriter, r *http.Request, c *caller, file string, part io.Reader, maxLen time.Duration) (s store.Sound, reason string, ok bool) {
	staged, err := a.o.Blobs.Stage(part)
	if err != nil {
		uploadError(w, r, err)
		return store.Sound{}, "", false
	}
	info, err := a.o.Probe(r.Context(), staged.Path)
	if errors.Is(err, audio.ErrNotAudio) {
		staged.Discard()
		return store.Sound{}, "It isn't an audio file.", true
	}
	if err != nil {
		staged.Discard()
		internalError(w, r, "probe upload", err)
		return store.Sound{}, "", false
	}
	if info.Duration > maxLen {
		staged.Discard()
		return store.Sound{}, fmt.Sprintf("It is %s long; a Sound is at most %s.", seconds(info.Duration), seconds(maxLen)), true
	}
	name := store.CleanTag(strings.TrimSuffix(file, filepath.Ext(file)))
	if name == "" {
		name = "Untitled"
	}
	// A delete mustn't remove the blob between its commit and the Sound
	// that uses it.
	a.o.Blobs.Lock()
	defer a.o.Blobs.Unlock()
	if err := staged.Commit(); err != nil {
		staged.Discard()
		internalError(w, r, "store upload", err)
		return store.Sound{}, "", false
	}
	s, err = a.o.Store.CreateSound(r.Context(), staged.Hash, name, info.Duration, c.user.ID, time.Now())
	if err != nil {
		internalError(w, r, "create Sound", err)
		return store.Sound{}, "", false
	}
	return s, "", true
}

// noSuchSoundMsg is the 404 for a Sound that doesn't exist.
const noSuchSoundMsg = "No such Sound."

func noSuchSound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, noSuchSoundMsg)
}

// soundFromPath returns the Sound the path's {id} names, or answers 404:
// the one lookup of a Sound by path, for playing, editing and deleting.
func (a *api) soundFromPath(w http.ResponseWriter, r *http.Request) (store.Sound, bool) {
	id, ok := pathID(w, r, noSuchSoundMsg)
	if !ok {
		return store.Sound{}, false
	}
	s, err := a.o.Store.Sound(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		noSuchSound(w)
		return store.Sound{}, false
	}
	if err != nil {
		internalError(w, r, "look up Sound", err)
		return store.Sound{}, false
	}
	return s, true
}

// optionalVolume is a JSON field that may be left out, null for the
// default, or a volume in percent.
type optionalVolume struct {
	set bool
	// v is the volume, nil for null.
	v *int
}

func (o *optionalVolume) UnmarshalJSON(b []byte) error {
	o.set = true
	return json.Unmarshal(b, &o.v)
}

type soundEdit struct {
	Name   *string        `json:"name"`
	Volume optionalVolume `json:"volume"`
}

// editSound renames a Sound, sets its own volume, or both.
func (a *api) editSound(w http.ResponseWriter, r *http.Request, c *caller) {
	s, ok := a.soundFromPath(w, r)
	if !ok {
		return
	}
	var e soundEdit
	if !readJSON(w, r, &e, "Send a JSON object with name or volume.") {
		return
	}
	if e.Name != nil {
		name, ok := cleanName(*e.Name)
		if !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("A Sound's name is 1 to %d characters.", maxNameRunes))
			return
		}
		s.Name = name
	}
	switch v := e.Volume.v; {
	case !e.Volume.set:
	case v == nil:
		s.Volume = 0
	case *v < 1 || *v > 100:
		writeError(w, http.StatusBadRequest, "A Sound's volume is 1 to 100 %, or null for the default.")
		return
	default:
		s.Volume = *v
	}
	if err := a.o.Store.EditSound(r.Context(), s.ID, s.Name, s.Volume); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			noSuchSound(w)
			return
		}
		internalError(w, r, "edit Sound", err)
		return
	}
	s, ok = a.soundFromPath(w, r)
	if !ok {
		return
	}
	slog.InfoContext(r.Context(), "Sound edited", "sound_id", s.ID, "by", c.user.ID)
	a.record(r, c.user, activity.SoundEdited, s.Name, "")
	writeJSON(w, http.StatusOK, newSoundInfo(s))
}

// deleteSound deletes a Sound, and its blob once no Track or Sound uses
// it. A Sound playing goes on to its end: its audio is open already.
func (a *api) deleteSound(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, noSuchSoundMsg)
	if !ok {
		return
	}
	// Hold uploads back, so none puts a new Track or Sound on a blob
	// about to go.
	a.o.Blobs.Lock()
	defer a.o.Blobs.Unlock()
	s, unused, err := a.o.Store.DeleteSound(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		noSuchSound(w)
		return
	}
	if err != nil {
		internalError(w, r, "delete Sound", err)
		return
	}
	if unused {
		if err := a.o.Blobs.Remove(s.Blob); err != nil {
			// The Sound is gone either way; the blob is only wasted space.
			slog.ErrorContext(r.Context(), "remove a blob nothing uses", "blob", s.Blob, "err", err)
		}
	}
	slog.InfoContext(r.Context(), "Sound deleted", "sound_id", s.ID, "by", c.user.ID)
	a.record(r, c.user, activity.SoundDeleted, s.Name, "")
	w.WriteHeader(http.StatusNoContent)
}

// seconds writes d as people read a Sound's length, such as "15 s" or
// "2.5 s".
func seconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', -1, 64) + " s"
}
