package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// streamRequest is a link to play as a Stream now, or to queue. Skip,
// if set, is a link to a video handled already, such as the one a link
// named besides its playlist: if url is a playlist, its item of that
// video is left out of the offer and of what is queued (a save still
// adds it to the Library Playlist).
type streamRequest struct {
	URL   string `json:"url"`
	Queue bool   `json:"queue"`
	Skip  string `json:"skip"`
}

// playlists is how a web link request takes a playlist: offered first,
// skipping the video it names.
func (req streamRequest) playlists() linkjobs.Playlists {
	return linkjobs.OfferPlaylists.Skipping(strings.TrimSpace(req.Skip))
}

// streamLink plays a link as the caller's Stream now, or adds it to the
// end of the Queue (PRD 4.5). It answers once it can play, which may take
// until an Egress connects. A playlist link it doesn't queue: it answers
// with an offer, which confirmStream carries on.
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
	if !a.o.Jobs.CanStream() {
		writeError(w, http.StatusServiceUnavailable, "This Host plays no links.")
		return
	}
	if a.o.Instances.Status(in.ID).State != instance.Connected {
		notConnected(w)
		return
	}
	// The job ends with the request: closing the page cancels it.
	a.playStreams(w, r, c, in, req.Queue, a.o.Jobs.Stream(r.Context(), req.URL, c.user.ID, req.playlists()))
}

// confirmStream carries on a Stream job that offered a playlist: it
// plays the playlist's first item now and the others next, or adds them
// to the end of the Queue. It answers once the first can play.
func (a *api) confirmStream(w http.ResponseWriter, r *http.Request, c *caller) {
	in, req, ok := a.readConfirm(w, r)
	if !ok {
		return
	}
	// The job ends with the request: closing the page cancels it.
	job, ok := a.confirmLinkJob(r.Context(), w, r, c, linkjobs.Stream, nil)
	if !ok {
		return
	}
	a.playStreams(w, r, c, in, req.Queue, job)
}

// playStreams waits for job and plays what it gives on in: the first now
// and the others next, or all at the end of the Queue if queue. It
// answers with the job's offer instead, if it made one.
func (a *api) playStreams(w http.ResponseWriter, r *http.Request, c *caller, in store.Instance, queue bool, job *linkjobs.Job) {
	out, err := job.Wait(r.Context())
	tracks := out.Tracks
	if err != nil {
		if r.Context().Err() != nil || linkJobCancelled(w, err) {
			return
		}
		slog.InfoContext(r.Context(), "a link didn't play", "url", job.Link(), "err", err)
		writeError(w, http.StatusUnprocessableEntity, "Can't play that link: "+strings.TrimSuffix(err.Error(), ".")+".")
		return
	}
	if out.Offer != nil {
		writeJSON(w, http.StatusOK, newOffered(job, *out.Offer))
		return
	}
	// Streaming may have been switched off, and the Queues emptied of
	// Streams, while the link was looked up.
	if !a.featureOn(w, r, feature.Streaming) {
		return
	}
	err = a.playOn(in.ID, c, tracks, queue)
	if errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	}
	if err != nil {
		internalError(w, r, "play a Stream", err)
		return
	}
	info := streamedInfo{instanceInfo: a.instanceInfo(in, c), inPlaylist: inPlaylist{PlaylistLink: out.List}}
	writeJSON(w, http.StatusOK, info)
}
