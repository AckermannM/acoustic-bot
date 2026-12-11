package server_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// fromAPlaylist is a link to a video opened from inside a playlist.
const fromAPlaylist = "https://www.youtube.com/watch?v=abc&list=PLx1&index=3"

// partOf is the playlist an answer names for a video sent from inside one.
type partOf struct {
	List string `json:"list"`
}

func TestAVideoFromAPlaylistPlaysAloneAndNamesThePlaylist(t *testing.T) {
	h, _, base := newLinkHost(t)
	res := h.owner.do(http.MethodPost, base+"/streams", `{"url":"`+fromAPlaylist+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("play: status = %d, body %s", res.Code, res.Body)
	}
	body := res.Body.Bytes()
	var got partOf
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.List != "https://www.youtube.com/playlist?list=PLx1" {
		t.Errorf("list = %q, want the playlist's own link", got.List)
	}
	var played streamedBody
	if err := json.Unmarshal(body, &played); err != nil {
		t.Fatal(err)
	}
	if played.Status.Playing == nil || len(played.Status.Queue) != 0 {
		t.Errorf("status = %+v, want the one Stream playing", played.Status)
	}

	res = h.owner.do(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)
	if got := decodeAs[partOf](t, res); got.List != "" {
		t.Errorf("list = %q for a plain link", got.List)
	}
}

func TestAVideoFromAPlaylistSavedAloneNamesThePlaylist(t *testing.T) {
	h, _, base := newSaveHost(t)
	res := h.owner.do(http.MethodPost, base+"/downloads", `{"url":"`+fromAPlaylist+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("play & save: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[partOf](t, res); got.List != "https://www.youtube.com/playlist?list=PLx1" {
		t.Errorf("list = %q, want the playlist's own link", got.List)
	}
}
