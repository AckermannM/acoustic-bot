package server

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// maxPlaylistTracks bounds the Tracks one request names, and a Playlist.
const maxPlaylistTracks = 10000

// maxPlaylistBodyBytes bounds a request that lists a Playlist's Tracks.
const maxPlaylistBodyBytes = 1 << 20

// playlistInfo is a Playlist as the API lists it.
type playlistInfo struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// CreatedBy is who created it, null once that User is gone.
	CreatedBy *userRef  `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
	// Length is how many Tracks it has; DurationMs how long they last.
	Length     int   `json:"length"`
	DurationMs int64 `json:"durationMs"`
	// SourceURL is the playlist link it was downloaded from, which its
	// refresh fetches new items from; null for one made by hand.
	SourceURL *string `json:"sourceUrl"`
}

// playlistDetail is a Playlist with its Tracks, in order.
type playlistDetail struct {
	playlistInfo
	Tracks []trackInfo `json:"tracks"`
}

// newPlaylistInfo is p as the API lists it.
func newPlaylistInfo(p store.Playlist) playlistInfo {
	info := playlistInfo{
		ID:         p.ID,
		Name:       p.Name,
		CreatedAt:  p.CreatedAt,
		Length:     p.Length,
		DurationMs: p.Duration.Milliseconds(),
	}
	if p.SourceURL != "" {
		info.SourceURL = &p.SourceURL
	}
	if p.CreatedBy != 0 {
		info.CreatedBy = &userRef{ID: p.CreatedBy, Username: p.CreatedByName}
	}
	return info
}

// listPlaylists returns every Playlist, or with ?track= those the Track is
// in: the warning before deleting it.
func (a *api) listPlaylists(w http.ResponseWriter, r *http.Request, _ *caller) {
	var all []store.Playlist
	var err error
	if q := r.URL.Query().Get("track"); q != "" {
		id, perr := strconv.ParseInt(q, 10, 64)
		if perr != nil {
			writeError(w, http.StatusBadRequest, "track is a Track's ID.")
			return
		}
		all, err = a.o.Store.PlaylistsWithTrack(r.Context(), id)
	} else {
		all, err = a.o.Store.Playlists(r.Context())
	}
	if err != nil {
		internalError(w, r, "list Playlists", err)
		return
	}
	out := make([]playlistInfo, 0, len(all))
	for _, p := range all {
		out = append(out, newPlaylistInfo(p))
	}
	writeJSON(w, http.StatusOK, out)
}

// playlistEdit is a request body that creates, edits or adds to a
// Playlist. trackIds and folderIds name Tracks; a folder stands for every
// Track in it and its subfolders, in tree order.
type playlistEdit struct {
	Name      *string `json:"name"`
	TrackIDs  []int64 `json:"trackIds"`
	FolderIDs []int64 `json:"folderIds"`
}

// readPlaylistEdit reads a playlistEdit, or answers 400.
func readPlaylistEdit(w http.ResponseWriter, r *http.Request, hint string) (playlistEdit, bool) {
	var e playlistEdit
	ok := readJSONUpTo(w, r, &e, hint, maxPlaylistBodyBytes)
	return e, ok
}

var (
	badPlaylistName = fmt.Sprintf("A Playlist's name is 1 to %d characters.", maxNameRunes)
	tooManyTracks   = fmt.Sprintf("A Playlist has at most %d Tracks.", maxPlaylistTracks)
)

// tracksOf returns the Track IDs e names, folders expanded, or answers with
// what is wrong.
func (a *api) tracksOf(w http.ResponseWriter, r *http.Request, e playlistEdit) ([]int64, bool) {
	ids := e.TrackIDs
	if len(e.FolderIDs) > 0 {
		inFolders, ok := a.folderTracks(w, r, e.FolderIDs)
		if !ok {
			return nil, false
		}
		for _, t := range inFolders {
			ids = append(ids, t.ID)
		}
	}
	if len(ids) > maxPlaylistTracks {
		writeError(w, http.StatusBadRequest, tooManyTracks)
		return nil, false
	}
	if ids == nil {
		ids = []int64{}
	}
	return ids, true
}

func (a *api) createPlaylist(w http.ResponseWriter, r *http.Request, c *caller) {
	e, ok := readPlaylistEdit(w, r, "Send a JSON object with name and, if you like, trackIds or folderIds.")
	if !ok {
		return
	}
	if e.Name == nil {
		writeError(w, http.StatusBadRequest, badPlaylistName)
		return
	}
	name, ok := cleanName(*e.Name)
	if !ok {
		writeError(w, http.StatusBadRequest, badPlaylistName)
		return
	}
	ids, ok := a.tracksOf(w, r, e)
	if !ok {
		return
	}
	p, err := a.o.Store.CreatePlaylist(r.Context(), name, ids, c.user.ID, time.Now())
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Track.")
		return
	}
	if err != nil {
		internalError(w, r, "create Playlist", err)
		return
	}
	slog.InfoContext(r.Context(), "Playlist created", "playlist_id", p.ID, "by", c.user.ID)
	a.record(r, c.user, activity.PlaylistCreated, p.Name, "")
	a.writePlaylist(w, r, p, http.StatusCreated)
}

// playlistFromPath returns the Playlist the path's {id} names, or answers
// 404.
func (a *api) playlistFromPath(w http.ResponseWriter, r *http.Request) (store.Playlist, bool) {
	id, ok := pathID(w, r, "No such Playlist.")
	if !ok {
		return store.Playlist{}, false
	}
	p, err := a.o.Store.Playlist(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Playlist.")
		return store.Playlist{}, false
	}
	if err != nil {
		internalError(w, r, "look up Playlist", err)
		return store.Playlist{}, false
	}
	return p, true
}

func (a *api) getPlaylist(w http.ResponseWriter, r *http.Request, _ *caller) {
	if p, ok := a.playlistFromPath(w, r); ok {
		a.writePlaylist(w, r, p, http.StatusOK)
	}
}

// writePlaylist answers with p and its Tracks.
func (a *api) writePlaylist(w http.ResponseWriter, r *http.Request, p store.Playlist, status int) {
	tracks, err := a.o.Store.PlaylistTracks(r.Context(), p.ID)
	if err != nil {
		internalError(w, r, "list a Playlist's Tracks", err)
		return
	}
	out := playlistDetail{playlistInfo: newPlaylistInfo(p), Tracks: make([]trackInfo, 0, len(tracks))}
	for _, t := range tracks {
		out.Tracks = append(out.Tracks, newTrackInfo(t))
	}
	writeJSON(w, status, out)
}

// mayChangePlaylist reports whether the caller may change p with the
// "own" or the "any" Permission.
func mayChangePlaylist(c *caller, p store.Playlist, own, anyPlaylist access.Permission) bool {
	return c.perms.Has(anyPlaylist) || (c.perms.Has(own) && p.CreatedBy != 0 && p.CreatedBy == c.user.ID)
}

// editablePlaylist returns the Playlist the path names if the caller may
// edit it, or answers with why not.
func (a *api) editablePlaylist(w http.ResponseWriter, r *http.Request, c *caller) (store.Playlist, bool) {
	p, ok := a.playlistFromPath(w, r)
	if !ok {
		return p, false
	}
	if !mayChangePlaylist(c, p, access.PlaylistsEditOwn, access.PlaylistsEditAny) {
		writeError(w, http.StatusForbidden, "You may edit only Playlists you created.")
		return p, false
	}
	return p, true
}

// editPlaylist renames a Playlist, replaces its Tracks, or both. trackIds
// (with folderIds) is the whole new list, in order.
func (a *api) editPlaylist(w http.ResponseWriter, r *http.Request, c *caller) {
	p, ok := a.editablePlaylist(w, r, c)
	if !ok {
		return
	}
	e, ok := readPlaylistEdit(w, r, "Send a JSON object with name, trackIds or both.")
	if !ok {
		return
	}
	if e.Name != nil {
		name, ok := cleanName(*e.Name)
		if !ok {
			writeError(w, http.StatusBadRequest, badPlaylistName)
			return
		}
		if err := a.o.Store.RenamePlaylist(r.Context(), p.ID, name); err != nil {
			playlistGone(w, r, err)
			return
		}
	}
	if e.TrackIDs != nil || e.FolderIDs != nil {
		ids, ok := a.tracksOf(w, r, e)
		if !ok {
			return
		}
		if err := a.o.Store.SetPlaylistTracks(r.Context(), p.ID, ids); err != nil {
			playlistGone(w, r, err)
			return
		}
	}
	a.reloadPlaylist(w, r, c, p.ID, "Playlist edited")
}

// addToPlaylist adds Tracks, and the Tracks in folders, to the end of a
// Playlist.
func (a *api) addToPlaylist(w http.ResponseWriter, r *http.Request, c *caller) {
	p, ok := a.editablePlaylist(w, r, c)
	if !ok {
		return
	}
	e, ok := readPlaylistEdit(w, r, "Send a JSON object with trackIds, folderIds or both.")
	if !ok {
		return
	}
	ids, ok := a.tracksOf(w, r, e)
	if !ok {
		return
	}
	if p.Length+len(ids) > maxPlaylistTracks {
		writeError(w, http.StatusBadRequest, tooManyTracks)
		return
	}
	if err := a.o.Store.AppendToPlaylist(r.Context(), p.ID, ids); err != nil {
		playlistGone(w, r, err)
		return
	}
	a.reloadPlaylist(w, r, c, p.ID, "Tracks added to a Playlist")
}

// reloadPlaylist answers with the Playlist as it is after a change.
func (a *api) reloadPlaylist(w http.ResponseWriter, r *http.Request, c *caller, id int64, msg string) {
	p, err := a.o.Store.Playlist(r.Context(), id)
	if err != nil {
		playlistGone(w, r, err)
		return
	}
	slog.InfoContext(r.Context(), msg, "playlist_id", id, "by", c.user.ID)
	a.record(r, c.user, activity.PlaylistEdited, p.Name, "")
	a.writePlaylist(w, r, p, http.StatusOK)
}

func (a *api) deletePlaylist(w http.ResponseWriter, r *http.Request, c *caller) {
	p, ok := a.playlistFromPath(w, r)
	if !ok {
		return
	}
	if !mayChangePlaylist(c, p, access.PlaylistsDeleteOwn, access.PlaylistsDeleteAny) {
		writeError(w, http.StatusForbidden, "You may delete only Playlists you created.")
		return
	}
	if err := a.o.Store.DeletePlaylist(r.Context(), p.ID); err != nil {
		playlistGone(w, r, err)
		return
	}
	slog.InfoContext(r.Context(), "Playlist deleted", "playlist_id", p.ID, "by", c.user.ID)
	a.record(r, c.user, activity.PlaylistDeleted, p.Name, "")
	w.WriteHeader(http.StatusNoContent)
}

// playlistGone answers for an error changing a Playlist: 404 when it, or a
// Track it was to get, is gone.
func playlistGone(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Playlist or Track.")
		return
	}
	internalError(w, r, "change Playlist", err)
}
