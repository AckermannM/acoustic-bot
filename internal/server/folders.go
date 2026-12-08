package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// folderInfo is a folder as the API shows it; parentId is null at the top
// of the Library.
type folderInfo struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	ParentID *int64 `json:"parentId"`
	// CreatedBy is who created it, null once that User is gone or for a
	// folder older than creators.
	CreatedBy *userRef `json:"createdBy"`
}

func newFolderInfo(f store.Folder) folderInfo {
	info := folderInfo{ID: f.ID, Name: f.Name, ParentID: idOrNull(f.Parent)}
	if f.CreatedBy != 0 {
		info.CreatedBy = &userRef{ID: f.CreatedBy, Username: f.CreatedByName}
	}
	return info
}

// idOrNull is id for JSON, null for 0.
func idOrNull(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

// optionalID is a JSON field that may be left out, null (0) or an ID.
type optionalID struct {
	set bool
	id  int64
}

func (o *optionalID) UnmarshalJSON(b []byte) error {
	o.set = true
	if bytes.Equal(b, []byte("null")) {
		o.id = 0
		return nil
	}
	if err := json.Unmarshal(b, &o.id); err != nil {
		return err
	}
	if o.id <= 0 {
		return errors.New("an ID is positive")
	}
	return nil
}

// maxNameRunes bounds a folder's name and a Track's title, artist and
// album as people type them, as long as a tag read from a file.
const maxNameRunes = store.MaxTagRunes

// cleanName trims a name people typed and reports whether it is usable:
// not blank, valid UTF-8 and not overly long.
func cleanName(s string) (string, bool) {
	s = strings.TrimSpace(s)
	return s, s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxNameRunes
}

func (a *api) listFolders(w http.ResponseWriter, r *http.Request, _ *caller) {
	all, err := a.o.Store.Folders(r.Context())
	if err != nil {
		internalError(w, r, "list folders", err)
		return
	}
	out := make([]folderInfo, 0, len(all))
	for _, f := range all {
		out = append(out, newFolderInfo(f))
	}
	writeJSON(w, http.StatusOK, out)
}

type folderEdit struct {
	Name     *string    `json:"name"`
	ParentID optionalID `json:"parentId"`
}

var badFolderName = fmt.Sprintf("A folder's name is 1 to %d characters.", maxNameRunes)

// folderCreate is a new folder: folderEdit, and whether to reuse a sibling
// of that name instead of refusing it.
type folderCreate struct {
	folderEdit
	Reuse bool `json:"reuse"`
}

// createFolder adds a folder, 201. With reuse, a folder of that name
// beside it, ignoring case, is answered instead with 200, so that dropped
// directories merge into existing folders.
func (a *api) createFolder(w http.ResponseWriter, r *http.Request, c *caller) {
	var e folderCreate
	if !readJSON(w, r, &e, "Send a JSON object with name and, for a subfolder, parentId.") {
		return
	}
	if e.Name == nil {
		writeError(w, http.StatusBadRequest, badFolderName)
		return
	}
	name, ok := cleanName(*e.Name)
	if !ok {
		writeError(w, http.StatusBadRequest, badFolderName)
		return
	}
	f, err := a.o.Store.CreateFolder(r.Context(), name, e.ParentID.id, c.user.ID, time.Now())
	if e.Reuse && errors.Is(err, store.ErrFolderNameTaken) {
		existing, err := a.o.Store.FolderNamed(r.Context(), e.ParentID.id, name)
		if errors.Is(err, store.ErrNotFound) {
			// Renamed or deleted since; it can be tried again.
			writeError(w, http.StatusConflict, "A folder beside it just changed. Try again.")
			return
		}
		if err != nil {
			internalError(w, r, "look up folder", err)
			return
		}
		writeJSON(w, http.StatusOK, newFolderInfo(existing))
		return
	}
	if !folderError(w, r, "create folder", err) {
		return
	}
	slog.InfoContext(r.Context(), "folder created", "folder_id", f.ID, "by", c.user.ID)
	a.record(r, c.user, activity.FolderCreated, f.Name, "")
	writeJSON(w, http.StatusCreated, newFolderInfo(f))
}

// editFolder renames a folder, moves it, or both.
func (a *api) editFolder(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "No such folder.")
	if !ok {
		return
	}
	var e folderEdit
	if !readJSON(w, r, &e, "Send a JSON object with name, parentId or both.") {
		return
	}
	if e.Name != nil {
		name, ok := cleanName(*e.Name)
		if !ok {
			writeError(w, http.StatusBadRequest, badFolderName)
			return
		}
		if !folderError(w, r, "rename folder", a.o.Store.RenameFolder(r.Context(), id, name)) {
			return
		}
	}
	if e.ParentID.set {
		if !folderError(w, r, "move folder", a.o.Store.MoveFolder(r.Context(), id, e.ParentID.id)) {
			return
		}
	}
	f, ok := a.folder(w, r, id)
	if !ok {
		return
	}
	slog.InfoContext(r.Context(), "folder edited", "folder_id", id, "by", c.user.ID)
	a.record(r, c.user, activity.FolderEdited, f.Name, "")
	writeJSON(w, http.StatusOK, newFolderInfo(f))
}

// folder returns the folder with that ID, or answers 404.
func (a *api) folder(w http.ResponseWriter, r *http.Request, id int64) (store.Folder, bool) {
	f, err := a.o.Store.Folder(r.Context(), id)
	if !folderError(w, r, "look up folder", err) {
		return store.Folder{}, false
	}
	return f, true
}

// deleteFolder deletes a folder with everything inside it, as a bulk
// delete of that folder alone does.
func (a *api) deleteFolder(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "No such folder.")
	if !ok {
		return
	}
	a.deleteLibraryItems(w, r, c, store.Items{Folders: []int64{id}}, false, "No such folder.")
}

// subfolderInfo is a folder as its parent lists it, with the total length
// of everything inside it.
type subfolderInfo struct {
	folderInfo
	DurationMs int64 `json:"durationMs"`
}

// contentsInfo is a folder's contents as the Library view shows them.
type contentsInfo struct {
	// Folder is the open folder, null at the top of the Library.
	Folder *folderInfo `json:"folder"`
	// Ancestors are the folders it is in, from the top down, for the
	// breadcrumb.
	Ancestors []folderInfo `json:"ancestors"`
	// Folders, Tracks and Stations are what it holds, each A–Z in
	// natural order.
	Folders  []subfolderInfo `json:"folders"`
	Tracks   []trackInfo     `json:"tracks"`
	Stations []stationInfo   `json:"stations"`
}

// folderContents returns what the folder ?folder= names holds, or the top
// of the Library without it.
func (a *api) folderContents(w http.ResponseWriter, r *http.Request, _ *caller) {
	var id int64
	if q := r.URL.Query().Get("folder"); q != "" {
		n, err := strconv.ParseInt(q, 10, 64)
		if err != nil || n <= 0 {
			writeError(w, http.StatusNotFound, "No such folder.")
			return
		}
		id = n
	}
	got, err := a.o.Store.FolderContents(r.Context(), id)
	if !folderError(w, r, "list folder contents", err) {
		return
	}
	slices.SortStableFunc(got.Folders, func(a, b store.Subfolder) int { return naturalCompare(a.Name, b.Name) })
	slices.SortStableFunc(got.Tracks, func(a, b store.Track) int { return naturalCompare(a.Title, b.Title) })
	slices.SortStableFunc(got.Stations, func(a, b store.Station) int { return naturalCompare(a.Name, b.Name) })

	out := contentsInfo{
		Ancestors: make([]folderInfo, 0, len(got.Ancestors)),
		Folders:   make([]subfolderInfo, 0, len(got.Folders)),
		Tracks:    make([]trackInfo, 0, len(got.Tracks)),
		Stations:  make([]stationInfo, 0, len(got.Stations)),
	}
	if id != 0 {
		f := newFolderInfo(got.Folder)
		out.Folder = &f
	}
	for _, f := range got.Ancestors {
		out.Ancestors = append(out.Ancestors, newFolderInfo(f))
	}
	for _, f := range got.Folders {
		out.Folders = append(out.Folders, subfolderInfo{newFolderInfo(f.Folder), f.Duration.Milliseconds()})
	}
	for _, t := range got.Tracks {
		out.Tracks = append(out.Tracks, newTrackInfo(t))
	}
	for _, s := range got.Stations {
		out.Stations = append(out.Stations, newStationInfo(s))
	}
	writeJSON(w, http.StatusOK, out)
}

// folderError reports whether an operation on a folder succeeded, and
// otherwise answers for err.
func folderError(w http.ResponseWriter, r *http.Request, what string, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "No such folder.")
	case errors.Is(err, store.ErrFolderNameTaken):
		writeError(w, http.StatusConflict, "A folder beside it already has that name.")
	case errors.Is(err, store.ErrFolderCycle):
		writeError(w, http.StatusConflict, "A folder can't be moved into itself or its own subfolders.")
	default:
		internalError(w, r, what, err)
	}
	return false
}
