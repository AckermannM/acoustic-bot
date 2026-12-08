package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// Links turns links into Streams; *streams.Streamer is one.
type Links interface {
	// Resolve returns the Streams link stands for, as user asks for them:
	// one, or a playlist's first items. Its errors are fit to show user.
	Resolve(ctx context.Context, link string, user int64) ([]instance.Track, error)
}

// streamRequest is a link to play as a Stream now, or to queue.
type streamRequest struct {
	URL   string `json:"url"`
	Queue bool   `json:"queue"`
}

// streamLink plays a link as the caller's Stream now, its playlist's other
// items next, or adds them to the end of the Queue (PRD 4.5). It answers
// once the first can play, which may take until an Egress connects.
func (a *api) streamLink(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	var req streamRequest
	if !readJSON(w, r, &req, "Send a JSON object with url, and queue: true to add it to the Queue.") {
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	if req.URL == "" {
		writeError(w, http.StatusBadRequest, "Send the link to play as url.")
		return
	}
	if a.o.Links == nil {
		writeError(w, http.StatusServiceUnavailable, "This Host plays no links.")
		return
	}
	if a.o.Instances.Status(in.ID).State != instance.Connected {
		notConnected(w)
		return
	}
	tracks, err := a.o.Links.Resolve(r.Context(), req.URL, c.user.ID)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		slog.InfoContext(r.Context(), "a link didn't play", "url", req.URL, "err", err)
		writeError(w, http.StatusUnprocessableEntity, "Can't play that link: "+strings.TrimSuffix(err.Error(), ".")+".")
		return
	}
	items := queueItems(c, tracks)
	if req.Queue {
		_, err = a.o.Instances.EnqueueAll(in.ID, items, false)
	} else {
		err = a.o.Instances.Play(in.ID, tracks[0])
		if err == nil && len(items) > 1 {
			_, err = a.o.Instances.EnqueueAll(in.ID, items[1:], true)
		}
	}
	if errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	}
	if err != nil {
		internalError(w, r, "play a Stream", err)
		return
	}
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

func (a *api) getStreamCache(w http.ResponseWriter, r *http.Request, _ *caller) {
	l, err := a.o.Store.StreamCacheLimits(r.Context())
	if err != nil {
		internalError(w, r, "look up the Stream cache's limits", err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// putStreamCache sets how long and how much the Stream cache keeps. It
// shrinks to them at its next pruning.
func (a *api) putStreamCache(w http.ResponseWriter, r *http.Request, c *caller) {
	var l store.StreamCacheLimits
	if !readJSON(w, r, &l, "Send a JSON object with maxAgeDays and maxGB.") {
		return
	}
	err := a.o.Store.SetStreamCacheLimits(r.Context(), l)
	if errors.Is(err, store.ErrBadStreamCacheLimits) {
		writeError(w, http.StatusBadRequest, "The Stream cache keeps audio for at least a day and up to some GB above 0.")
		return
	}
	if err != nil {
		internalError(w, r, "set the Stream cache's limits", err)
		return
	}
	slog.InfoContext(r.Context(), "Stream cache limits set", "max_age_days", l.MaxAgeDays, "max_gb", l.MaxGB, "by", c.user.ID)
	writeJSON(w, http.StatusOK, l)
}
