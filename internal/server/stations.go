package server

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// maxStationURLBytes bounds a Station's link.
const maxStationURLBytes = 2048

// stationInfo is a Station as the API shows it.
type stationInfo struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	// FolderID is the folder it is in, null at the top of the Library.
	FolderID *int64 `json:"folderId"`
	// AddedBy is who added it, null once that User is gone.
	AddedBy   *userRef  `json:"addedBy"`
	CreatedAt time.Time `json:"createdAt"`
}

func newStationInfo(s store.Station) stationInfo {
	info := stationInfo{ID: s.ID, Name: s.Name, URL: s.URL, FolderID: idOrNull(s.Folder), CreatedAt: s.CreatedAt}
	if s.AddedBy != 0 {
		info.AddedBy = &userRef{ID: s.AddedBy, Username: s.AddedByName}
	}
	return info
}

const (
	badStationName = "A Station's name is 1 to 255 characters."
	badStationURL  = "A Station's link is an http:// or https:// URL."
)

// cleanStationURL trims a Station's link and reports whether it is
// usable: an absolute http or https URL with a host. Other schemes are
// refused, since FFmpeg would open them too, local files included.
func cleanStationURL(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxStationURLBytes {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return s, true
}

type stationCreate struct {
	Name     *string    `json:"name"`
	URL      *string    `json:"url"`
	FolderID optionalID `json:"folderId"`
}

// createStation adds a Station to the Library (Library add), into a
// folder or at the top. Nothing is downloaded: the Station keeps only its
// link.
func (a *api) createStation(w http.ResponseWriter, r *http.Request, c *caller) {
	var e stationCreate
	if !readJSON(w, r, &e, "Send a JSON object with name, url and, for a folder, folderId.") {
		return
	}
	var name, link string
	ok := e.Name != nil
	if ok {
		name, ok = cleanName(*e.Name)
	}
	if !ok {
		writeError(w, http.StatusBadRequest, badStationName)
		return
	}
	ok = e.URL != nil
	if ok {
		link, ok = cleanStationURL(*e.URL)
	}
	if !ok {
		writeError(w, http.StatusBadRequest, badStationURL)
		return
	}
	s, err := a.o.Store.CreateStation(r.Context(), name, link, e.FolderID.id, c.user.ID, time.Now())
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such folder.")
		return
	}
	if err != nil {
		internalError(w, r, "add Station", err)
		return
	}
	slog.InfoContext(r.Context(), "Station added", "station_id", s.ID, "by", c.user.ID)
	a.record(r, c.user, activity.StationAdded, s.Name, "")
	writeJSON(w, http.StatusCreated, newStationInfo(s))
}

const noSuchStation = "No such Station."

// stationFromPath returns the Station the path's {id} names, or answers
// 404.
func (a *api) stationFromPath(w http.ResponseWriter, r *http.Request) (store.Station, bool) {
	id, ok := pathID(w, r, noSuchStation)
	if !ok {
		return store.Station{}, false
	}
	s, err := a.o.Store.Station(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, noSuchStation)
		return store.Station{}, false
	}
	if err != nil {
		internalError(w, r, "look up Station", err)
		return store.Station{}, false
	}
	return s, true
}

// mayChangeStation reports whether the caller may change s with the "own"
// or the "any" Permission.
func mayChangeStation(c *caller, s store.Station, own, anyStation access.Permission) bool {
	return c.perms.Has(anyStation) || (c.perms.Has(own) && s.AddedBy != 0 && s.AddedBy == c.user.ID)
}

type stationEdit struct {
	Name     *string    `json:"name"`
	URL      *string    `json:"url"`
	FolderID optionalID `json:"folderId"`
}

// editStation renames a Station or changes its link (edit own or any),
// moves it to another folder (organise folders), or both. The edit
// reaches queued copies; one that plays now plays on from the link it
// opened.
func (a *api) editStation(w http.ResponseWriter, r *http.Request, c *caller) {
	s, ok := a.stationFromPath(w, r)
	if !ok {
		return
	}
	var e stationEdit
	if !readJSON(w, r, &e, "Send a JSON object with name, url or folderId.") {
		return
	}
	edit := e.Name != nil || e.URL != nil
	if edit && !mayChangeStation(c, s, access.LibraryEditOwn, access.LibraryEditAny) {
		writeError(w, http.StatusForbidden, "You may edit only Stations you added.")
		return
	}
	if e.FolderID.set && !c.perms.Has(access.LibraryFolders) {
		writeError(w, http.StatusForbidden, "You lack the Permission "+string(access.LibraryFolders)+".")
		return
	}
	name, link := s.Name, s.URL
	if e.Name != nil {
		if name, ok = cleanName(*e.Name); !ok {
			writeError(w, http.StatusBadRequest, badStationName)
			return
		}
	}
	if e.URL != nil {
		if link, ok = cleanStationURL(*e.URL); !ok {
			writeError(w, http.StatusBadRequest, badStationURL)
			return
		}
	}
	if edit {
		if err := a.o.Store.SetStation(r.Context(), s.ID, name, link); err != nil {
			stationGone(w, r, err)
			return
		}
		s.Name, s.URL = name, link
		a.o.Instances.RenameStation(instance.NewStation(s))
	}
	if e.FolderID.set {
		_, err := a.o.Store.MoveItems(r.Context(), store.Items{Stations: []int64{s.ID}}, e.FolderID.id)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "No such folder.")
			return
		}
		if err != nil {
			internalError(w, r, "move Station", err)
			return
		}
	}
	s, ok = a.stationFromPath(w, r)
	if !ok {
		return
	}
	slog.InfoContext(r.Context(), "Station edited", "station_id", s.ID, "by", c.user.ID)
	a.record(r, c.user, activity.StationEdited, s.Name, "")
	writeJSON(w, http.StatusOK, newStationInfo(s))
}

// deleteStation removes a Station (delete own or any), as a bulk delete
// of that Station alone does.
func (a *api) deleteStation(w http.ResponseWriter, r *http.Request, c *caller) {
	s, ok := a.stationFromPath(w, r)
	if !ok {
		return
	}
	if !mayChangeStation(c, s, access.LibraryDeleteOwn, access.LibraryDeleteAny) {
		writeError(w, http.StatusForbidden, "You may delete only Stations you added.")
		return
	}
	a.deleteLibraryItems(w, r, c, store.Items{Stations: []int64{s.ID}}, false, noSuchStation)
}

// stationGone answers for an error changing a Station: 404 when it is
// gone.
func stationGone(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, noSuchStation)
		return
	}
	internalError(w, r, "change Station", err)
}
