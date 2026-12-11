package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// trackRequest names a Track or a Station in the Library, or a folder
// that stands for every Track in it and its subfolders.
type trackRequest struct {
	TrackID   int64 `json:"trackId"`
	StationID int64 `json:"stationId"`
	FolderID  int64 `json:"folderId"`
}

// libraryTracks returns the Tracks the request body names, as an Instance
// plays them: one Track, one Station, or a folder's Tracks in tree order.
// Otherwise it answers with what went wrong.
func (a *api) libraryTracks(w http.ResponseWriter, r *http.Request) ([]instance.Track, bool) {
	var req trackRequest
	if !readJSON(w, r, &req, "Send a JSON object with trackId, stationId or folderId.") {
		return nil, false
	}
	if req.StationID != 0 {
		s, err := a.o.Store.Station(r.Context(), req.StationID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, noSuchStation)
			return nil, false
		}
		if err != nil {
			internalError(w, r, "look up Station", err)
			return nil, false
		}
		return []instance.Track{instance.NewStation(s)}, true
	}
	var tracks []store.Track
	if req.FolderID != 0 {
		var ok bool
		if tracks, ok = a.folderTracks(w, r, []int64{req.FolderID}); !ok {
			return nil, false
		}
		if len(tracks) == 0 {
			writeError(w, http.StatusBadRequest, "The folder has no Tracks.")
			return nil, false
		}
	} else {
		t, err := a.o.Store.Track(r.Context(), req.TrackID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "No such Track.")
			return nil, false
		}
		if err != nil {
			internalError(w, r, "look up Track", err)
			return nil, false
		}
		tracks = []store.Track{t}
	}
	out := make([]instance.Track, 0, len(tracks))
	for _, t := range tracks {
		pt, err := a.library().Playable(t)
		if err != nil {
			internalError(w, r, "find the Track's audio", err)
			return nil, false
		}
		out = append(out, pt)
	}
	return out, true
}

// queueItems are tracks as the caller adds them to a Queue.
func queueItems(c *caller, tracks []instance.Track) []instance.QueueItem {
	items := make([]instance.QueueItem, 0, len(tracks))
	for _, t := range tracks {
		items = append(items, instance.QueueItem{Track: t, Adder: c.adder()})
	}
	return items
}

// playOn plays tracks for the caller on the Instance id: the first now
// and the others next, or all at the end of the Queue if queue.
func (a *api) playOn(id int64, c *caller, tracks []instance.Track, queue bool) error {
	if len(tracks) == 0 {
		return nil
	}
	items := queueItems(c, tracks)
	if queue {
		_, err := a.o.Instances.EnqueueAll(id, items, false)
		return err
	}
	if err := a.o.Instances.Play(id, tracks[0]); err != nil {
		return err
	}
	if len(items) > 1 {
		_, err := a.o.Instances.EnqueueAll(id, items[1:], true)
		return err
	}
	return nil
}

// adder is the caller as the adder of a Queue item.
func (c *caller) adder() instance.Adder {
	return instance.Adder{AddedBy: c.user.ID, By: c.user.Username}
}

func (a *api) enqueue(w http.ResponseWriter, r *http.Request, c *caller) {
	a.addToQueue(w, r, c, false)
}

func (a *api) enqueueFront(w http.ResponseWriter, r *http.Request, c *caller) {
	a.addToQueue(w, r, c, true)
}

// addToQueue adds a Track, or a folder's Tracks, to the Instance's Queue,
// at its end or from position 1. While nothing plays, the first plays at
// once.
func (a *api) addToQueue(w http.ResponseWriter, r *http.Request, c *caller, front bool) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	tracks, ok := a.libraryTracks(w, r)
	if !ok {
		return
	}
	if _, err := a.o.Instances.EnqueueAll(in.ID, queueItems(c, tracks), front); errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	} else if err != nil {
		internalError(w, r, "queue Track", err)
		return
	}
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

func (a *api) removeFromQueue(w http.ResponseWriter, r *http.Request, c *caller) {
	a.editQueue(w, r, c, func(in store.Instance, item int64) error {
		var name string
		for _, it := range a.o.Instances.Status(in.ID).Queue {
			if it.ID == item {
				name = it.Track.Name()
			}
		}
		if err := a.o.Instances.RemoveFromQueue(in.ID, item); err != nil {
			return err
		}
		a.record(r, c.user, activity.QueueRemoved, name, in.Settings.Name)
		return nil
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
		return a.o.Instances.MoveInQueue(in.ID, item, req.Position)
	})
}

// clearedQueue answers a clear: how many items it removed, and the
// Instance as it is now.
type clearedQueue struct {
	Removed  int          `json:"removed"`
	Instance instanceInfo `json:"instance"`
}

// clearQueue removes every upcoming Queue item. What plays now plays on.
func (a *api) clearQueue(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	n, err := a.o.Instances.ClearQueue(in.ID)
	if errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	}
	if err != nil {
		internalError(w, r, "clear the Queue", err)
		return
	}
	a.record(r, c.user, activity.QueueCleared, count(n, "item", "items"), in.Settings.Name)
	writeJSON(w, http.StatusOK, clearedQueue{Removed: n, Instance: a.instanceInfo(in, c)})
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
	var skipped string
	if p := a.o.Instances.Status(in.ID).Playing; p != nil {
		skipped = p.Name()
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
	a.record(r, c.user, activity.QueueSkipped, skipped, in.Settings.Name)
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

// previous goes back to the Track before, or starts the current one again
// after its first 3 s. The Track it leaves returns to the Queue as the
// caller's, unless it came from the Queue.
func (a *api) previous(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	err := a.o.Instances.Previous(in.ID, c.adder())
	a.answerControl(w, r, c, in, "go back", err)
}
