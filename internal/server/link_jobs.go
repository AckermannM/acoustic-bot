package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/AckermannM/acoustic-bot/internal/feature"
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
	// Playlist and Items are a playlist's name and item count, once read;
	// Count is how many of them it would play or save (offered).
	Playlist string `json:"playlist,omitempty"`
	Items    int    `json:"items,omitempty"`
	Count    int    `json:"count,omitempty"`
	// Item is the title of the item fetched (fetching).
	Item string `json:"item,omitempty"`
	// Saved of Total items of a playlist save are saved (saving).
	Saved int `json:"saved,omitempty"`
	Total int `json:"total,omitempty"`
	// Failed items of a playlist save couldn't be saved; Stopped weren't
	// started because downloading links was switched off, for Reason.
	Failed  int    `json:"failed,omitempty"`
	Stopped int    `json:"stopped,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// Error says why a failed job failed, fit to show its owner.
	Error string `json:"error,omitempty"`
}

func (a *api) newLinkJobInfo(s linkjobs.State) linkJobInfo {
	out := linkJobInfo{
		ID: s.ID, Kind: s.Kind, Link: s.Link, Phase: string(s.Phase),
		Egress: s.Egress, WaitSeconds: int(s.Wait.Seconds()),
		Playlist: s.Playlist, Items: s.Items, Count: s.Count, Item: s.Item, Saved: s.Saved, Total: s.Total,
		Failed: s.Failed, Stopped: s.Stopped,
	}
	if s.Stopped > 0 {
		out.Reason = a.features.Reason(feature.Downloads)
	}
	if s.Err != nil {
		out.Error = s.Err.Error()
	}
	return out
}

const noLinkJob = "There is no such link job running."

// offered answers a link request whose Link job read a playlist and
// waits to be confirmed: nothing is queued yet.
type offered struct {
	Offer offerInfo `json:"offer"`
}

// offerInfo is the playlist a Link job offers, under the job's ID.
type offerInfo struct {
	Job  int64         `json:"job"`
	Kind linkjobs.Kind `json:"kind"`
	Link string        `json:"link"`
	// Playlist and Items are its name and item count; Count is how many
	// of them would be queued (the Host's cap).
	Playlist string `json:"playlist"`
	Items    int    `json:"items"`
	Count    int    `json:"count"`
}

func newOffered(job *linkjobs.Job, o linkjobs.Offer) offered {
	return offered{offerInfo{Job: job.ID(), Kind: job.State().Kind, Link: job.State().Link, Playlist: o.Playlist, Items: o.Items, Count: o.Count}}
}

// confirmRequest confirms a Link job's offer.
type confirmRequest struct {
	Queue bool `json:"queue"`
}

const noOffer = "There is no such link job waiting for a confirmation."

// confirmLinkJob carries on the caller's offered Link job of the path's
// job ID and kind, on ctx, a save queueing its pending items with place,
// or answers why not.
func (a *api) confirmLinkJob(ctx context.Context, w http.ResponseWriter, r *http.Request, c *caller, kind linkjobs.Kind, place linkjobs.Place) (*linkjobs.Job, bool) {
	id, ok := pathInt(w, r, "job", noOffer)
	if !ok {
		return nil, false
	}
	job, err := a.o.Jobs.Confirm(ctx, id, c.user.ID, kind, place)
	var saving *linkjobs.SavingError
	switch {
	case errors.Is(err, linkjobs.ErrNoJob):
		writeError(w, http.StatusNotFound, noOffer)
	case errors.Is(err, linkjobs.ErrNotYourOffer):
		writeError(w, http.StatusForbidden, "Only whoever started a link job may confirm it.")
	case errors.Is(err, linkjobs.ErrNotOffered):
		writeError(w, http.StatusConflict, "That link job isn't waiting for a confirmation.")
	case errors.As(err, &saving):
		writeRefusal(w, http.StatusConflict, codeAlreadySaving,
			fmt.Sprintf("You're already saving %s (%d of %d); cancel it or wait.", saving.Playlist, saving.Done, saving.Total))
	case err != nil:
		internalError(w, r, "confirm a link job", err)
	default:
		return job, true
	}
	return nil, false
}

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
