package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// sourceRef names an Instance's idle or startup source: a Track or a
// Playlist.
type sourceRef struct {
	TrackID    int64 `json:"trackId,omitempty"`
	PlaylistID int64 `json:"playlistId,omitempty"`
}

// newSourceRef is s for the API: null for nothing.
func newSourceRef(s store.Source) *sourceRef {
	if s.IsZero() {
		return nil
	}
	return &sourceRef{TrackID: s.Track, PlaylistID: s.Playlist}
}

// library is the Library as Instances play it.
func (a *api) library() instance.Library {
	return instance.Library{Store: a.o.Store, TrackPath: a.o.Blobs.Path}
}

// playlistRequest names the Playlist to play and, optionally, the Track
// to start at.
type playlistRequest struct {
	PlaylistID int64          `json:"playlistId"`
	Start      *playlistStart `json:"start"`
}

// playlistStart is the Track a Playlist starts at: its index in the
// Playlist from 0, since a Playlist can hold a Track twice, and the ID of
// the Track the client expects there, which catches a Playlist edited
// since the client loaded it.
type playlistStart struct {
	Index   int   `json:"index"`
	TrackID int64 `json:"trackId"`
}

// playPlaylist plays a Playlist on the Instance from its start, or from
// the Track asked for, in place of what plays; the Queue stays and wins
// whenever a Track ends.
func (a *api) playPlaylist(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	var req playlistRequest
	if !readJSON(w, r, &req, "Send a JSON object with playlistId and, optionally, start: {index, trackId}.") {
		return
	}
	p, err := a.library().Playlist(r.Context(), req.PlaylistID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Playlist.")
		return
	}
	if err != nil {
		internalError(w, r, "load Playlist", err)
		return
	}
	if req.Start == nil {
		err = a.o.Instances.PlayPlaylist(in.ID, p)
	} else {
		at := req.Start.Index
		if at < 0 {
			writeError(w, http.StatusBadRequest, "The start index counts from 0.")
			return
		}
		if at >= len(p.Tracks) || p.Tracks[at].ID != req.Start.TrackID {
			writeError(w, http.StatusConflict, "The Playlist has changed. Reload it and try again.")
			return
		}
		err = a.o.Instances.PlayPlaylistAt(in.ID, p, at)
	}
	switch {
	case errors.Is(err, instance.ErrNotConnected):
		notConnected(w)
	case errors.Is(err, instance.ErrEmptyPlaylist):
		writeError(w, http.StatusBadRequest, "The Playlist has no Tracks.")
	case err != nil:
		internalError(w, r, "play Playlist", err)
	default:
		writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
	}
}

// pause holds what the Instance plays at its position, until resume.
// Pausing a paused Instance changes nothing.
func (a *api) pause(w http.ResponseWriter, r *http.Request, c *caller) {
	a.pauseOrResume(w, r, c, a.o.Instances.Pause)
}

// resume plays on what the Instance paused, from where it stopped.
func (a *api) resume(w http.ResponseWriter, r *http.Request, c *caller) {
	a.pauseOrResume(w, r, c, a.o.Instances.Resume)
}

func (a *api) pauseOrResume(w http.ResponseWriter, r *http.Request, c *caller, do func(id int64) error) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	a.answerControl(w, r, c, in, "pause or resume", do(in.ID))
}

// controlConflicts are the errors with which an Instance refuses a
// playback control in the state it is in, and the code and sentence of
// the 409 for each.
var controlConflicts = []struct {
	err  error
	code refusalCode
	msg  string
}{
	{instance.ErrNotConnected, codeInstanceOffline, notConnectedMsg},
	{instance.ErrNothingPlaying, codeNothingPlaying, "Nothing is playing."},
	{instance.ErrNotPaused, codeNothingPaused, "Nothing is paused."},
	{instance.ErrNotSeekable, codeNotSeekable, "Can't seek in live audio."},
	{instance.ErrNothingBefore, codeNothingBefore, "There is nothing to go back to."},
}

// answerControl answers a playback control on the Instance in that
// returned err: with the Instance as GET shows it, a 409 when the
// Instance's state refused it, or a 500, logged as failing to do what.
func (a *api) answerControl(w http.ResponseWriter, r *http.Request, c *caller, in store.Instance, what string, err error) {
	if err == nil {
		writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
		return
	}
	for _, x := range controlConflicts {
		if errors.Is(err, x.err) {
			writeRefusal(w, http.StatusConflict, x.code, x.msg)
			return
		}
	}
	internalError(w, r, what, err)
}

// repeatRequest is the repeat mode to set.
type repeatRequest struct {
	Mode store.RepeatMode `json:"mode"`
}

// setRepeat sets what the Instance repeats: "off", "one" or "playlist".
func (a *api) setRepeat(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	var req repeatRequest
	if !readJSON(w, r, &req, `Send a JSON object with mode, "off", "one" or "playlist".`) {
		return
	}
	if !req.Mode.Valid() {
		writeError(w, http.StatusBadRequest, `The repeat mode is "off", "one" or "playlist".`)
		return
	}
	if err := a.o.Store.SetInstanceRepeat(r.Context(), in.ID, req.Mode); err != nil {
		internalError(w, r, "set repeat", err)
		return
	}
	in.Repeat = req.Mode
	a.o.Instances.SetRepeat(in.ID, in.Repeat)
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

// shuffleRequest says whether to shuffle; it is required.
type shuffleRequest struct {
	Shuffle *bool `json:"shuffle"`
}

// setShuffle sets whether the Instance shuffles its Playlist.
func (a *api) setShuffle(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	const hint = "Send a JSON object with shuffle, true or false."
	var req shuffleRequest
	if !readJSON(w, r, &req, hint) {
		return
	}
	if req.Shuffle == nil {
		writeError(w, http.StatusBadRequest, hint)
		return
	}
	if err := a.o.Store.SetInstanceShuffle(r.Context(), in.ID, *req.Shuffle); err != nil {
		internalError(w, r, "set shuffle", err)
		return
	}
	in.Shuffle = *req.Shuffle
	a.o.Instances.SetShuffle(in.ID, in.Shuffle)
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

// seekRequest is where to seek: positionMs from the Track's start, or
// offsetMs from where it plays now; exactly one.
type seekRequest struct {
	PositionMs *int64 `json:"positionMs"`
	OffsetMs   *int64 `json:"offsetMs"`
}

// seek plays the Track that plays on the Instance from another position.
// A position below 0 is 0; one at or past the Track's end acts like next.
func (a *api) seek(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	const hint = "Send a JSON object with positionMs, from the Track's start, or offsetMs, from where it plays now."
	var req seekRequest
	if !readJSON(w, r, &req, hint) {
		return
	}
	var err error
	switch {
	case req.PositionMs != nil && req.OffsetMs == nil:
		err = a.o.Instances.SeekTo(in.ID, time.Duration(*req.PositionMs)*time.Millisecond)
	case req.OffsetMs != nil && req.PositionMs == nil:
		err = a.o.Instances.SeekBy(in.ID, time.Duration(*req.OffsetMs)*time.Millisecond)
	default:
		writeError(w, http.StatusBadRequest, hint)
		return
	}
	a.answerControl(w, r, c, in, "seek", err)
}
