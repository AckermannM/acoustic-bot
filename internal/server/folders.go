package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

// folderInfo is a folder as the API shows it; parentId is null at the top
// of the Library.
type folderInfo struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	ParentID *int64 `json:"parentId"`
}

func newFolderInfo(f store.Folder) folderInfo {
	return folderInfo{ID: f.ID, Name: f.Name, ParentID: idOrNull(f.Parent)}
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
const maxNameRunes = maxTagRunes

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

func (a *api) createFolder(w http.ResponseWriter, r *http.Request, c *caller) {
	var e folderEdit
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
	f, err := a.o.Store.CreateFolder(r.Context(), name, e.ParentID.id, time.Now())
	if !folderError(w, r, "create folder", err) {
		return
	}
	slog.InfoContext(r.Context(), "folder created", "folder_id", f.ID, "by", c.user.ID)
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

func (a *api) deleteFolder(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "No such folder.")
	if !ok {
		return
	}
	if !folderError(w, r, "delete folder", a.o.Store.DeleteFolder(r.Context(), id)) {
		return
	}
	slog.InfoContext(r.Context(), "folder deleted", "folder_id", id, "by", c.user.ID)
	w.WriteHeader(http.StatusNoContent)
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
	case errors.Is(err, store.ErrFolderNotEmpty):
		writeError(w, http.StatusConflict, "Only an empty folder can be deleted. Move or delete what is in it first.")
	default:
		internalError(w, r, what, err)
	}
	return false
}
