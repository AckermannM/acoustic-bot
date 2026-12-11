package server_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// fromAPlaylist is a link to a video opened from inside a playlist, which
// the fakes' lookup reports (as yt-dlp's Info.List does) as wholePlaylist.
const (
	fromAPlaylist = "https://x/video-from-a-playlist"
	wholePlaylist = "https://x/whole-playlist"
)

// listOf is the playlist a lookup of link reports it named besides its
// video.
func listOf(link string) string {
	if link == fromAPlaylist {
		return wholePlaylist
	}
	return ""
}

// inPlaylist is the playlist an answer names for a video sent from inside
// one.
type inPlaylist struct {
	PlaylistLink string `json:"playlistLink"`
}

func TestAVideoFromAPlaylistPlaysAloneAndNamesThePlaylist(t *testing.T) {
	h, _, base := newLinkHost(t)
	res := h.owner.do(http.MethodPost, base+"/streams", `{"url":"`+fromAPlaylist+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("play: status = %d, body %s", res.Code, res.Body)
	}
	body := res.Body.Bytes()
	var got inPlaylist
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.PlaylistLink != wholePlaylist {
		t.Errorf("playlistLink = %q, want the playlist's own link", got.PlaylistLink)
	}
	var played streamedBody
	if err := json.Unmarshal(body, &played); err != nil {
		t.Fatal(err)
	}
	if played.Status.Playing == nil || len(played.Status.Queue) != 0 {
		t.Errorf("status = %+v, want the one Stream playing", played.Status)
	}

	res = h.owner.do(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)
	if got := decodeAs[inPlaylist](t, res); got.PlaylistLink != "" {
		t.Errorf("playlistLink = %q for a plain link", got.PlaylistLink)
	}
}

func TestAVideoFromAPlaylistSavedAloneNamesThePlaylist(t *testing.T) {
	h, _, base := newSaveHost(t)
	res := h.owner.do(http.MethodPost, base+"/downloads", `{"url":"`+fromAPlaylist+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("play & save: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[inPlaylist](t, res); got.PlaylistLink != wholePlaylist {
		t.Errorf("playlistLink = %q, want the playlist's own link", got.PlaylistLink)
	}
}
