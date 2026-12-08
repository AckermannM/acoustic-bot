// Package weblink tells web links from everything else a user may send
// where a link is wanted. yt-dlp and FFmpeg open far more than web links
// (local files, search prefixes, other protocols), so only these reach
// them.
package weblink

import (
	"errors"
	"net/url"
)

// ErrNotALink refuses what isn't a web link. Its text is fit to show
// whoever sent it.
var ErrNotALink = errors.New("that isn't a web link: send one that starts with https://")

// Valid reports whether s is an absolute http or https URL with a host.
func Valid(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}
