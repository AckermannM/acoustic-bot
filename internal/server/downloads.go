package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// Downloads saves links to the Library; *downloads.Downloader is one.
// Its errors are fit to show the caller.
type Downloads interface {
	Download(ctx context.Context, link string, user int64, perms access.Set) (downloads.Result, error)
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
	// Playlist is the Library Playlist a playlist link became, null for
	// one video.
	Playlist *playlistInfo `json:"playlist"`
	Tracks   []trackInfo   `json:"tracks"`
}

// downloadLink saves a link to the Library for the caller and plays it
// now, its playlist's other items next, or adds them to the end of the
// Queue (PRD 4.5, Play & save). A link already in the Library isn't
// downloaded again. It answers once everything is saved.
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
	if a.o.Downloads == nil {
		writeError(w, http.StatusServiceUnavailable, "This Host saves no links.")
		return
	}
	if a.o.Instances.Status(in.ID).State != instance.Connected {
		notConnected(w)
		return
	}
	res, err := a.o.Downloads.Download(r.Context(), req.URL, c.user.ID, c.perms)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		slog.InfoContext(r.Context(), "a link wasn't saved", "url", req.URL, "err", err)
		writeError(w, http.StatusUnprocessableEntity, "Can't save that link: "+strings.TrimSuffix(err.Error(), ".")+".")
		return
	}
	out := savedInfo{Added: res.Added, Failed: res.Failed, Tracks: make([]trackInfo, 0, len(res.Tracks))}
	if res.Playlist != nil {
		p := newPlaylistInfo(*res.Playlist)
		out.Playlist = &p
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
		if req.Queue {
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
		if r.Context().Err() != nil {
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
		if r.Context().Err() != nil {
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
	writeJSON(w, http.StatusOK, refreshedPlaylist{playlistInfo: newPlaylistInfo(p), Added: res.Added, Failed: res.Failed})
}

// linkSettings are the Host settings for saving links.
type linkSettings struct {
	// PlaylistMax is how many items of a playlist link are saved.
	PlaylistMax int `json:"playlistMax"`
}

func (a *api) getLinkSettings(w http.ResponseWriter, r *http.Request, _ *caller) {
	n, err := a.o.Store.LinkPlaylistMax(r.Context())
	if err != nil {
		internalError(w, r, "look up the playlist cap", err)
		return
	}
	writeJSON(w, http.StatusOK, linkSettings{PlaylistMax: n})
}

func (a *api) putLinkSettings(w http.ResponseWriter, r *http.Request, c *caller) {
	var s linkSettings
	if !readJSON(w, r, &s, "Send a JSON object with playlistMax.") {
		return
	}
	err := a.o.Store.SetLinkPlaylistMax(r.Context(), s.PlaylistMax)
	if errors.Is(err, store.ErrBadLinkPlaylistMax) {
		writeError(w, http.StatusBadRequest, "A playlist link saves between 1 and 5000 items.")
		return
	}
	if err != nil {
		internalError(w, r, "set the playlist cap", err)
		return
	}
	slog.InfoContext(r.Context(), "playlist cap set", "playlist_max", s.PlaylistMax, "by", c.user.ID)
	writeJSON(w, http.StatusOK, s)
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
