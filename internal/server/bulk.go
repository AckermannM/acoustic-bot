package server

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// itemList names folders, Tracks and Stations for a bulk operation, as a
// request sends them.
type itemList struct {
	FolderIDs  []int64 `json:"folderIds"`
	TrackIDs   []int64 `json:"trackIds"`
	StationIDs []int64 `json:"stationIds"`
}

// empty reports whether it names nothing.
func (l itemList) empty() bool {
	return len(l.FolderIDs) == 0 && len(l.TrackIDs) == 0 && len(l.StationIDs) == 0
}

// items is what it names, as the store takes it.
func (l itemList) items() store.Items {
	return store.Items{Folders: l.FolderIDs, Tracks: l.TrackIDs, Stations: l.StationIDs}
}

// movedInfo is an item a bulk move moved, with the folder it was in, null
// at the top of the Library, so that it can be put back.
type movedInfo struct {
	ID   int64  `json:"id"`
	From *int64 `json:"from"`
}

func newMovedInfos(ms []store.Moved) []movedInfo {
	out := make([]movedInfo, 0, len(ms))
	for _, m := range ms {
		out = append(out, movedInfo{m.ID, idOrNull(m.From)})
	}
	return out
}

// moveItems moves folders, Tracks and Stations into a folder, or to the
// top of the Library, all or nothing (organise folders).
func (a *api) moveItems(w http.ResponseWriter, r *http.Request, c *caller) {
	var body struct {
		itemList
		Target optionalID `json:"target"`
	}
	const usage = "Send a JSON object with folderIds, trackIds, stationIds and target, null for the top of the Library."
	if !readJSON(w, r, &body, usage) {
		return
	}
	if body.empty() || !body.Target.set {
		writeError(w, http.StatusBadRequest, usage)
		return
	}
	moved, err := a.o.Store.MoveItems(r.Context(), body.items(), body.Target.id)
	if !itemsError(w, r, "move folders and Tracks", err) {
		return
	}
	slog.InfoContext(r.Context(), "folders, Tracks and Stations moved", "folders", len(moved.Folders),
		"tracks", len(moved.Tracks), "stations", len(moved.Stations), "target", body.Target.id, "by", c.user.ID)
	writeJSON(w, http.StatusOK, struct {
		Folders  []movedInfo `json:"folders"`
		Tracks   []movedInfo `json:"tracks"`
		Stations []movedInfo `json:"stations"`
	}{newMovedInfos(moved.Folders), newMovedInfos(moved.Tracks), newMovedInfos(moved.Stations)})
}

// maxNames bounds the names a delete's dry run shows.
const maxNames = 10

// trackRef names a Track, or a Station by its name.
type trackRef struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	// Station is set when it names a Station.
	Station bool `json:"station,omitempty"`
}

// deletionInfo is what a delete would take away, as its dry run answers
// it, and why it is refused, as a refused delete answers it.
type deletionInfo struct {
	// Error is set when the delete is refused.
	Error string `json:"error,omitempty"`
	// Folders, Tracks and Stations count everything that would go.
	Folders  int `json:"folders"`
	Tracks   int `json:"tracks"`
	Stations int `json:"stations"`
	// Names are the first few folders, Tracks and Stations listed,
	// without those inside a listed folder.
	Names []string `json:"names"`
	// Blockers are the Tracks and Stations the caller may not delete:
	// while there are any, nothing is deleted.
	Blockers []trackRef `json:"blockers"`
}

// errDryRun and errBlocked stop a delete before anything changes: it was
// only a dry run, or the caller may not delete every Track and Station in
// it.
var (
	errDryRun  = errors.New("dry run")
	errBlocked = errors.New("blocked")
)

// deleteItems deletes folders, with everything inside them, Tracks and
// Stations, all or nothing; with dryRun it only answers what would go.
func (a *api) deleteItems(w http.ResponseWriter, r *http.Request, c *caller) {
	var body struct {
		itemList
		DryRun bool `json:"dryRun"`
	}
	const usage = "Send a JSON object with folderIds, trackIds, stationIds and, to only see what would go, dryRun."
	if !readJSON(w, r, &body, usage) {
		return
	}
	if body.empty() {
		writeError(w, http.StatusBadRequest, usage)
		return
	}
	a.deleteLibraryItems(w, r, c, body.items(), body.DryRun, "No such folder, Track or Station.")
}

// deleteLibraryItems deletes what items lists (or with dryRun answers what
// would go): folders need organise folders, and every Track and Station
// deleted, those inside folders included, delete own or any. On a
// shortfall it answers 403 naming those the caller may not delete. Deleted
// Tracks and Stations leave every Queue, and then blobs no Track uses any
// more are removed.
func (a *api) deleteLibraryItems(w http.ResponseWriter, r *http.Request, c *caller, items store.Items, dryRun bool, notFound string) {
	if len(items.Folders) > 0 && !c.perms.Has(access.LibraryFolders) {
		writeError(w, http.StatusForbidden, "You lack the Permission "+string(access.LibraryFolders)+".")
		return
	}
	if !dryRun {
		// Hold uploads back, so none puts a new Track on a blob about to go.
		a.blobMu.Lock()
		defer a.blobMu.Unlock()
	}
	var info deletionInfo
	d, err := a.o.Store.DeleteItems(r.Context(), items, func(d store.Deletion) error {
		info = newDeletionInfo(c, d)
		switch {
		case dryRun:
			return errDryRun
		case len(info.Blockers) > 0:
			return errBlocked
		}
		return nil
	})
	switch {
	case errors.Is(err, errDryRun):
		writeJSON(w, http.StatusOK, info)
		return
	case errors.Is(err, errBlocked):
		info.Error = "You may delete only Tracks and Stations you added. Others added those listed."
		writeJSON(w, http.StatusForbidden, info)
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, notFound)
		return
	case err != nil:
		internalError(w, r, "delete folders and Tracks", err)
		return
	}
	for _, t := range d.Tracks {
		a.o.Instances.ForgetTrack(t.ID)
	}
	for _, s := range d.Stations {
		a.o.Instances.ForgetStation(s.ID)
	}
	for _, b := range d.UnusedBlobs {
		if err := a.o.Blobs.Remove(b); err != nil {
			// The Tracks are gone either way; the blob is only wasted space.
			slog.ErrorContext(r.Context(), "remove a blob no Track uses", "blob", b, "err", err)
		}
	}
	slog.InfoContext(r.Context(), "folders, Tracks and Stations deleted",
		"folders", len(d.Folders), "tracks", len(d.Tracks), "stations", len(d.Stations), "by", c.user.ID)
	w.WriteHeader(http.StatusNoContent)
}

// newDeletionInfo sums up d for the caller c.
func newDeletionInfo(c *caller, d store.Deletion) deletionInfo {
	info := deletionInfo{
		Folders:  len(d.Folders),
		Tracks:   len(d.Tracks),
		Stations: len(d.Stations),
		Names:    d.Names[:min(len(d.Names), maxNames)],
		Blockers: []trackRef{},
	}
	for _, t := range d.Tracks {
		if !mayChange(c, t, access.LibraryDeleteOwn, access.LibraryDeleteAny) {
			info.Blockers = append(info.Blockers, trackRef{ID: t.ID, Title: t.Title})
		}
	}
	for _, s := range d.Stations {
		if !mayChangeStation(c, s, access.LibraryDeleteOwn, access.LibraryDeleteAny) {
			info.Blockers = append(info.Blockers, trackRef{ID: s.ID, Title: s.Name, Station: true})
		}
	}
	return info
}

// itemsError reports whether a bulk operation succeeded, and otherwise
// answers for err.
func itemsError(w http.ResponseWriter, r *http.Request, what string, err error) bool {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such folder, Track or Station.")
		return false
	}
	return folderError(w, r, what, err)
}
