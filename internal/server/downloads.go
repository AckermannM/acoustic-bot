package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// Downloads saves links to the Library; *downloads.Downloader is one.
// Its errors are fit to show the caller.
type Downloads interface {
	SaveStream(ctx context.Context, t instance.Track, user int64) (store.Track, bool, error)
	Refresh(ctx context.Context, id, user int64) (downloads.Result, error)
}

// CookieJar keeps the YouTube cookies an Owner may give yt-dlp;
// ytdlp.Cookies is one.
type CookieJar interface {
	Set() bool
	Save(text string) error
	Clear() error
}

// savedInfo is what Play & save saved and what the Instance plays now.
type savedInfo struct {
	Instance instanceInfo `json:"instance"`
	// Added is how many Tracks are new to the Library; Failed how many of
	// a playlist's items couldn't be downloaded.
	Added  int `json:"added"`
	Failed int `json:"failed"`
	stopped
	// Playlist is the Library Playlist a playlist link became, null for
	// one video.
	Playlist *playlistInfo `json:"playlist"`
	Tracks   []trackInfo   `json:"tracks"`
	partOf
}

// stopped is how many of a playlist's items weren't started because
// downloading links was switched off meanwhile, and the reason; "" if
// none.
type stopped struct {
	Stopped int    `json:"stopped"`
	Reason  string `json:"reason"`
}

func (a *api) stoppedBy(n int) stopped {
	if n == 0 {
		return stopped{}
	}
	return stopped{Stopped: n, Reason: a.features.Reason(feature.Downloads)}
}

// downloadOff answers 409 with the reason if err says downloading links
// went off before anything started.
func (a *api) downloadOff(w http.ResponseWriter, err error) bool {
	if !errors.Is(err, downloads.ErrOff) {
		return false
	}
	a.writeFeatureOff(w, feature.Downloads)
	return true
}

// downloadLink saves a link to the Library for the caller and plays it
// now, or adds it to the end of the Queue (PRD 4.5, Play & save). A link
// already in the Library isn't downloaded again. It answers once it is
// saved. A new playlist link it doesn't save: it answers with an offer,
// which confirmSave carries on.
func (a *api) downloadLink(w http.ResponseWriter, r *http.Request, c *caller) {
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
		writeError(w, http.StatusBadRequest, "Send the link to save as url.")
		return
	}
	if !a.o.Jobs.CanSave() {
		writeError(w, http.StatusServiceUnavailable, "This Host saves no links.")
		return
	}
	if a.o.Instances.Status(in.ID).State != instance.Connected {
		notConnected(w)
		return
	}
	// The job ends with the request: closing the page cancels it.
	a.playSaved(w, r, c, in, req.Queue, a.o.Jobs.Save(r.Context(), req.URL, c.user.ID, c.perms, linkjobs.OfferPlaylists, nil))
}

// confirmedSave answers the confirmation of a playlist save: the job, as
// it is now. Its "linkJob" events tell the rest.
type confirmedSave struct {
	Job linkJobInfo `json:"job"`
}

// confirmSave carries on a save job that offered a playlist, in the
// background, and answers at once: the save puts the playlist's items in
// the Queue as pending items, the first played now and the others next,
// or all at the end of the Queue, then saves them one by one into the
// Library, and the Library Playlist. It goes on if the page is closed.
func (a *api) confirmSave(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	var req confirmRequest
	if !readJSON(w, r, &req, "Send a JSON object, with queue: true to add the playlist to the Queue.") {
		return
	}
	if a.o.Instances.Status(in.ID).State != instance.Connected {
		notConnected(w)
		return
	}
	place := func(pending []instance.Track) error { return a.playOn(in.ID, c, pending, req.Queue) }
	job, ok := a.confirmLinkJob(context.WithoutCancel(r.Context()), w, r, c, linkjobs.Save, place)
	if !ok {
		return
	}
	writeJSON(w, http.StatusAccepted, confirmedSave{Job: a.newLinkJobInfo(job.State())})
}

// playSaved waits for job and plays what it saved on in: the first now
// and the others next, or all at the end of the Queue if queue. It
// answers with the job's offer instead, if it made one.
func (a *api) playSaved(w http.ResponseWriter, r *http.Request, c *caller, in store.Instance, queue bool, job *linkjobs.Job) {
	done, err := job.Wait(r.Context())
	res := done.Saved
	if err != nil {
		if r.Context().Err() != nil || linkJobCancelled(w, err) || a.downloadOff(w, err) {
			return
		}
		slog.InfoContext(r.Context(), "a link wasn't saved", "url", job.State().Link, "err", err)
		writeError(w, http.StatusUnprocessableEntity, "Can't save that link: "+strings.TrimSuffix(err.Error(), ".")+".")
		return
	}
	if done.Offer != nil {
		writeJSON(w, http.StatusOK, newOffered(job, *done.Offer))
		return
	}
	out := savedInfo{Added: res.Added, Failed: res.Failed, stopped: a.stoppedBy(res.Stopped), Tracks: make([]trackInfo, 0, len(res.Tracks))}
	if res.Playlist != nil {
		p := newPlaylistInfo(*res.Playlist)
		out.Playlist = &p
	} else {
		out.partOf = partOfLink(job.State().Link)
	}
	tracks := make([]instance.Track, 0, len(res.Tracks))
	for _, t := range res.Tracks {
		pt, err := a.library().Playable(t)
		if err != nil {
			internalError(w, r, "find a saved Track's audio", err)
			return
		}
		tracks = append(tracks, pt)
		out.Tracks = append(out.Tracks, newTrackInfo(t))
	}
	if len(tracks) > 0 {
		items := queueItems(c, tracks)
		if queue {
			_, err = a.o.Instances.EnqueueAll(in.ID, items, false)
		} else {
			err = a.o.Instances.Play(in.ID, tracks[0])
			if err == nil && len(items) > 1 {
				_, err = a.o.Instances.EnqueueAll(in.ID, items[1:], true)
			}
		}
	}
	if errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	}
	if err != nil {
		internalError(w, r, "play a saved Track", err)
		return
	}
	out.Instance = a.instanceInfo(in, c)
	writeJSON(w, http.StatusOK, out)
}

// savedStream is the Track a Stream was saved as.
type savedStream struct {
	Track trackInfo `json:"track"`
	// Added is false if the Stream's link was in the Library already.
	Added bool `json:"added"`
}

// saveNowPlaying saves the Stream the Instance plays now to the Library,
// from the Stream cache, without downloading it again (PRD 4.5).
func (a *api) saveNowPlaying(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	if a.o.Downloads == nil {
		writeError(w, http.StatusServiceUnavailable, "This Host saves no links.")
		return
	}
	playing := a.o.Instances.Status(in.ID).Playing
	if playing == nil || !playing.Stream {
		writeError(w, http.StatusConflict, "No Stream plays now: only a Stream from a link can be saved to the Library.")
		return
	}
	t, added, err := a.o.Downloads.SaveStream(r.Context(), *playing, c.user.ID)
	if err != nil {
		if r.Context().Err() != nil || a.downloadOff(w, err) {
			return
		}
		slog.InfoContext(r.Context(), "a Stream wasn't saved", "url", playing.URL, "err", err)
		writeError(w, http.StatusUnprocessableEntity, "Can't save that Stream: "+strings.TrimSuffix(err.Error(), ".")+".")
		return
	}
	writeJSON(w, http.StatusOK, savedStream{Track: newTrackInfo(t), Added: added})
}

// refreshedPlaylist is a Playlist after a refresh, and what it brought.
type refreshedPlaylist struct {
	playlistInfo
	Added  int `json:"added"`
	Failed int `json:"failed"`
	stopped
}

// refreshPlaylist fetches the new items of a Playlist's link and adds
// them to its end (PRD 4.5). It changes the Playlist, so it needs edit own
// or any as well.
func (a *api) refreshPlaylist(w http.ResponseWriter, r *http.Request, c *caller) {
	p, ok := a.editablePlaylist(w, r, c)
	if !ok {
		return
	}
	if a.o.Downloads == nil {
		writeError(w, http.StatusServiceUnavailable, "This Host saves no links.")
		return
	}
	res, err := a.o.Downloads.Refresh(r.Context(), p.ID, c.user.ID)
	switch {
	case errors.Is(err, downloads.ErrNotFromLink):
		writeError(w, http.StatusConflict, "That Playlist wasn't downloaded from a link, so there is nothing to refresh it from.")
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "No such Playlist.")
		return
	case err != nil:
		if r.Context().Err() != nil || a.downloadOff(w, err) {
			return
		}
		slog.InfoContext(r.Context(), "a Playlist wasn't refreshed", "playlist_id", p.ID, "err", err)
		writeError(w, http.StatusUnprocessableEntity, "Can't refresh that Playlist: "+strings.TrimSuffix(err.Error(), ".")+".")
		return
	}
	if res.Playlist != nil {
		p = *res.Playlist
	}
	slog.InfoContext(r.Context(), "Playlist refreshed", "playlist_id", p.ID, "added", res.Added, "by", c.user.ID)
	writeJSON(w, http.StatusOK, refreshedPlaylist{playlistInfo: newPlaylistInfo(p), Added: res.Added, Failed: res.Failed, stopped: a.stoppedBy(res.Stopped)})
}

// cookiesInfo says whether YouTube cookies are set. The cookies are never
// shown again.
type cookiesInfo struct {
	Set bool `json:"set"`
}

func (a *api) getCookies(w http.ResponseWriter, _ *http.Request, _ *caller) {
	writeJSON(w, http.StatusOK, cookiesInfo{Set: a.o.Cookies != nil && a.o.Cookies.Set()})
}

// putCookies saves the YouTube cookies every later yt-dlp run gets.
func (a *api) putCookies(w http.ResponseWriter, r *http.Request, c *caller) {
	if a.o.Cookies == nil {
		writeError(w, http.StatusServiceUnavailable, "This Host keeps no yt-dlp cookies.")
		return
	}
	var req struct {
		Cookies string `json:"cookies"`
	}
	if !readJSON(w, r, &req, "Send a JSON object with cookies, in the Netscape cookies.txt format.") {
		return
	}
	err := a.o.Cookies.Save(req.Cookies)
	if errors.Is(err, ytdlp.ErrNoCookies) {
		writeError(w, http.StatusBadRequest, "Paste the cookies, in the Netscape cookies.txt format.")
		return
	}
	if err != nil {
		internalError(w, r, "save the yt-dlp cookies", err)
		return
	}
	slog.InfoContext(r.Context(), "yt-dlp cookies saved", "by", c.user.ID)
	writeJSON(w, http.StatusOK, cookiesInfo{Set: true})
}

func (a *api) deleteCookies(w http.ResponseWriter, r *http.Request, c *caller) {
	if a.o.Cookies != nil {
		if err := a.o.Cookies.Clear(); err != nil {
			internalError(w, r, "delete the yt-dlp cookies", err)
			return
		}
	}
	slog.InfoContext(r.Context(), "yt-dlp cookies deleted", "by", c.user.ID)
	writeJSON(w, http.StatusOK, cookiesInfo{Set: false})
}
