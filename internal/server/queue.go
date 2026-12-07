package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// trackRequest names a Track in the Library.
type trackRequest struct {
	TrackID int64 `json:"trackId"`
}

// libraryTrack returns the Track the request body's trackId names, as an
// Instance plays it, or answers with what went wrong.
func (a *api) libraryTrack(w http.ResponseWriter, r *http.Request) (instance.Track, bool) {
	var req trackRequest
	if !readJSON(w, r, &req, "Send a JSON object with trackId.") {
		return instance.Track{}, false
	}
	t, err := a.o.Store.Track(r.Context(), req.TrackID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Track.")
		return instance.Track{}, false
	}
	if err != nil {
		internalError(w, r, "look up Track", err)
		return instance.Track{}, false
	}
	path, err := a.o.Blobs.Path(t.Blob)
	if err != nil {
		internalError(w, r, "find the Track's audio", err)
		return instance.Track{}, false
	}
	return instance.NewTrack(t, path), true
}

func (a *api) enqueue(w http.ResponseWriter, r *http.Request, c *caller) {
	a.addToQueue(w, r, c, false)
}

func (a *api) enqueueFront(w http.ResponseWriter, r *http.Request, c *caller) {
	a.addToQueue(w, r, c, true)
}

// addToQueue adds a Track to the Instance's Queue, at its end or at
// position 1. While nothing plays, it plays at once.
func (a *api) addToQueue(w http.ResponseWriter, r *http.Request, c *caller, front bool) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	t, ok := a.libraryTrack(w, r)
	if !ok {
		return
	}
	it := instance.QueueItem{Track: t, AddedBy: c.user.ID, By: c.user.Username}
	if _, err := a.o.Instances.Enqueue(in.ID, it, front); errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	} else if err != nil {
		internalError(w, r, "queue Track", err)
		return
	}
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

// mayManage says which Queue items the caller may reorder and remove on
// in: every item with manage Queue any, their own with manage Queue own.
func mayManage(c *caller, in store.Instance) func(instance.QueueItem) bool {
	perms := c.on(in)
	return func(it instance.QueueItem) bool {
		return perms.Has(access.QueueManageAny) ||
			(perms.Has(access.QueueManageOwn) && it.AddedBy != 0 && it.AddedBy == c.user.ID)
	}
}

func (a *api) removeFromQueue(w http.ResponseWriter, r *http.Request, c *caller) {
	a.editQueue(w, r, c, func(in store.Instance, item int64) error {
		return a.o.Instances.RemoveFromQueue(in.ID, item, mayManage(c, in))
	})
}

type moveItemRequest struct {
	// Position counts from 1.
	Position int `json:"position"`
}

func (a *api) moveInQueue(w http.ResponseWriter, r *http.Request, c *caller) {
	var req moveItemRequest
	if !readJSON(w, r, &req, "Send a JSON object with position, counted from 1.") {
		return
	}
	if req.Position < 1 {
		writeError(w, http.StatusBadRequest, "Positions count from 1.")
		return
	}
	a.editQueue(w, r, c, func(in store.Instance, item int64) error {
		return a.o.Instances.MoveInQueue(in.ID, item, req.Position, mayManage(c, in))
	})
}

// editQueue applies edit to the Queue item the path's {item} names.
func (a *api) editQueue(w http.ResponseWriter, r *http.Request, c *caller, edit func(store.Instance, int64) error) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	item, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err == nil {
		err = edit(in, item)
	} else {
		err = instance.ErrNoSuchItem
	}
	switch {
	case errors.Is(err, instance.ErrNotConnected):
		notConnected(w)
	case errors.Is(err, instance.ErrNoSuchItem):
		writeError(w, http.StatusNotFound, "No such item in the Queue.")
	case errors.Is(err, instance.ErrNotAllowed):
		writeError(w, http.StatusForbidden, "You may change only the Queue items you added, and not move them past other people's.")
	case err != nil:
		internalError(w, r, "change the Queue", err)
	default:
		writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
	}
}

// next skips to the first Queue item, or stops when there is none.
func (a *api) next(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	err := a.o.Instances.Next(in.ID)
	if errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	}
	if err != nil {
		internalError(w, r, "skip", err)
		return
	}
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}
