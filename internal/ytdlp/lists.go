package ytdlp

import (
	"errors"
	"net/url"
	"strings"
)

// ErrMix refuses a link to a Mix with no video in it: a Mix is a list
// YouTube makes up for whoever looks, without end, so it never plays or
// saves whole (ADR-0005). Its text is fit to show whoever sent the link.
var ErrMix = errors.New("that link is a YouTube Mix, which never plays whole: send the link of one of its videos instead")

// mixPrefix starts the ID of every list YouTube generates as a Mix, and
// curatedPrefix the ID of a YouTube Music curated playlist, which starts
// the same but is a fixed list, not a Mix (ADR-0005).
const (
	mixPrefix     = "RD"
	curatedPrefix = "RDCLAK5uy_"
)

// isMixID reports whether a YouTube list ID is a Mix's.
func isMixID(id string) bool {
	return strings.HasPrefix(id, mixPrefix) && !strings.HasPrefix(id, curatedPrefix)
}

// youtubeLink is what a link to YouTube names: a video, a list, or both.
type youtubeLink struct {
	u     *url.URL
	video string
	list  string
}

// readYouTube reads link as a link to YouTube; ok is false for any other
// link.
func readYouTube(link string) (y youtubeLink, ok bool) {
	u, err := url.Parse(link)
	if err != nil {
		return youtubeLink{}, false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	q := u.Query()
	switch {
	case host == "youtu.be":
		y.video = strings.Trim(u.Path, "/")
	case host == "youtube.com" || strings.HasSuffix(host, ".youtube.com") || host == "youtube-nocookie.com":
		y.video = q.Get("v")
		for _, p := range []string{"/shorts/", "/live/", "/embed/"} {
			if id, found := strings.CutPrefix(u.Path, p); found && y.video == "" {
				y.video = strings.Trim(id, "/")
			}
		}
	default:
		return youtubeLink{}, false
	}
	y.u, y.list = u, q.Get("list")
	return y, true
}

// mix reports whether the link names a Mix.
func (y youtubeLink) mix() bool { return isMixID(y.list) }

// withoutList is the link without its list, so that only its video is
// looked up.
func (y youtubeLink) withoutList() string {
	u := *y.u
	q := u.Query()
	for _, k := range []string{"list", "index", "start_radio", "pp"} {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// playlist is the link of the list the link names besides its video, for
// a reply to say how to queue all of it; "" if it names no list, no video
// (the link is the list's own), or a Mix, which never plays whole.
func (y youtubeLink) playlist() string {
	if y.video == "" || y.list == "" || y.mix() {
		return ""
	}
	host := "www.youtube.com"
	if strings.EqualFold(y.u.Hostname(), "music.youtube.com") {
		host = "music.youtube.com"
	}
	u := url.URL{Scheme: "https", Host: host, Path: "/playlist", RawQuery: url.Values{"list": {y.list}}.Encode()}
	return u.String()
}

// playlistOf is the link of the playlist that link names besides its
// video, which a lookup doesn't expand (it is Info.List), for a reply to
// say how to queue all of it; "" if link names no such list.
func playlistOf(link string) string {
	if y, ok := readYouTube(link); ok {
		return y.playlist()
	}
	return ""
}

// SameVideo reports whether links a and b name the same video: by its ID
// for YouTube links, whatever their form (watch, youtu.be, shorts, with a
// list or not), else by the link itself.
func SameVideo(a, b string) bool {
	ya, okA := readYouTube(a)
	yb, okB := readYouTube(b)
	if okA && okB && ya.video != "" {
		return ya.video == yb.video
	}
	return strings.TrimSpace(a) == strings.TrimSpace(b)
}

// isMix reports whether info is a Mix that yt-dlp expanded, whatever link
// led to it.
func (i Info) isMix() bool {
	return i.IsPlaylist() && isMixID(i.ID) && strings.HasPrefix(i.Extractor, "Youtube")
}
