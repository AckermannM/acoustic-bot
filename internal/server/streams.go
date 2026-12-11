package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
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
	// Streaming may have been switched off, and the Queues emptied of
	// Streams, while the link was looked up.
	if !a.featureOn(w, r, feature.Streaming) {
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
	out := streamedInfo{instanceInfo: a.instanceInfo(in, c)}
	if len(tracks) == 1 {
		out.partOf = partOfLink(req.URL)
	}
	writeJSON(w, http.StatusOK, out)
}
