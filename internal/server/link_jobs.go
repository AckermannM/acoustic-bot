package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
)

// linkJobInfo is one state of a Link job, as the "linkJob" event shows it
// to the job's owner: its phase and what goes with it.
type linkJobInfo struct {
	ID   int64         `json:"id"`
	Kind linkjobs.Kind `json:"kind"`
	Link string        `json:"link"`
	// Phase is starting, waiting-for-egress, reading, fetching or saving
	// while the job runs, then done, failed or cancelled.
	Phase string `json:"phase"`
	// Egress names the Egress waited for, at most WaitSeconds
	// (waiting-for-egress).
	Egress      string `json:"egress,omitempty"`
	WaitSeconds int    `json:"waitSeconds,omitempty"`
	// Playlist and Items are a playlist's name and item count, once read.
	Playlist string `json:"playlist,omitempty"`
	Items    int    `json:"items,omitempty"`
	// Item is the title of the item fetched (fetching).
	Item string `json:"item,omitempty"`
	// Saved of Total items of a playlist save are saved (saving).
	Saved int `json:"saved,omitempty"`
	Total int `json:"total,omitempty"`
	// Error says why a failed job failed, fit to show its owner.
	Error string `json:"error,omitempty"`
}

func newLinkJobInfo(s linkjobs.State) linkJobInfo {
	out := linkJobInfo{
		ID: s.ID, Kind: s.Kind, Link: s.Link, Phase: string(s.Phase),
		Egress: s.Egress, WaitSeconds: int(s.Wait.Seconds()),
		Playlist: s.Playlist, Items: s.Items, Item: s.Item, Saved: s.Saved, Total: s.Total,
	}
	if s.Err != nil {
		out.Error = s.Err.Error()
	}
	return out
}

const noLinkJob = "There is no such link job running."

// cancelLinkJob cancels a running Link job: yt-dlp stops, and its Egress
// is released. Only whoever started it, or an Owner, may.
func (a *api) cancelLinkJob(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, noLinkJob)
	if !ok {
		return
	}
	err := a.o.Jobs.Cancel(id, c.user.ID, c.user.Owner)
	switch {
	case errors.Is(err, linkjobs.ErrNoJob):
		writeError(w, http.StatusNotFound, noLinkJob)
	case errors.Is(err, linkjobs.ErrNotYours):
		writeError(w, http.StatusForbidden, "Only whoever started a link job, or an Owner, may cancel it.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// linkJobCancelled answers 409 if err says the request's Link job was
// cancelled, by the cancel endpoint, while the request still waited.
func linkJobCancelled(w http.ResponseWriter, err error) bool {
	if !errors.Is(err, context.Canceled) {
		return false
	}
	writeRefusal(w, http.StatusConflict, codeLinkJobCancelled, "The link job was cancelled.")
	return true
}
