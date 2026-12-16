package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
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

// skipOffer asks c to queue the playlist link through route, skipping the
// video skip, and returns the offer.
func (h *host) skipOffer(c *client, base, route, link, skip string) offerBody {
	h.t.Helper()
	res := c.do(http.MethodPost, base+route, fmt.Sprintf(`{"url":%q,"queue":true,"skip":%q}`, link, skip))
	got := decodeAs[offerBody](h.t, res)
	if res.Code != http.StatusOK || got.Offer == nil {
		h.t.Fatalf("look up %s: status = %d, body %s; want an offer", link, res.Code, res.Body)
	}
	return got
}

func TestQueueingThePlaylistOfAVideoThatPlayedSkipsTheVideo(t *testing.T) {
	h, _, base := newLinkHost(t)
	h.mustDo(http.MethodPost, base+"/streams", `{"url":"https://x/1"}`)
	o := h.skipOffer(h.owner, base, "/streams", "https://x/playlist", "https://x/1").Offer
	if o.Items != 3 || o.Count != 2 || o.Skipped != 1 {
		t.Errorf("offer = %+v, want 3 items, 2 to queue, 1 skipped", o)
	}
	res := h.owner.do(http.MethodPost, fmt.Sprintf("%s/streams/%d/confirm", base, o.Job), `{"queue":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("confirm: status = %d, body %s", res.Code, res.Body)
	}
	st := decodeAs[streamedBody](t, res).Status
	var queued []string
	for _, q := range st.Queue {
		queued = append(queued, q.Track.Title)
	}
	if st.Playing == nil || st.Playing.Title != "1" || !slices.Equal(queued, []string{"Item 0", "Item 2"}) {
		t.Errorf("playing %+v, queue %q; want 1 playing, the playlist but it queued", st.Playing, queued)
	}
}

func TestSavingThePlaylistOfAVideoThatWasSavedQueuesTheRest(t *testing.T) {
	h, _, base := newSaveHost(t)
	h.mustDo(http.MethodPost, base+"/downloads", `{"url":"https://x/list/0"}`)
	events := h.events(h.owner)
	o := h.skipOffer(h.owner, base, "/downloads", "https://x/list", "https://x/list/0").Offer
	if o.Items != 2 || o.Count != 1 || o.Skipped != 1 {
		t.Errorf("offer = %+v, want 2 items, 1 to save and queue, 1 skipped", o)
	}
	res := h.owner.do(http.MethodPost, fmt.Sprintf("%s/downloads/%d/confirm", base, o.Job), `{"queue":true}`)
	if res.Code != http.StatusAccepted {
		t.Fatalf("confirm: status = %d, body %s", res.Code, res.Body)
	}
	jobs := events.untilJobEnds()
	if last := jobs[len(jobs)-1]; last.Phase != "done" || last.Saved != 2 {
		t.Errorf("the save ended %+v, want done, both items in the Playlist", last)
	}
	st := decodeAs[pendingStatus](t, h.owner.do(http.MethodGet, base, "")).Status
	if p := st.Playing; p == nil || p.Title != "list/0" {
		t.Errorf("playing %+v, want the video saved first", p)
	}
	if q := st.Queue; len(q) != 1 || q[0].Track.Title != "Item 1" {
		t.Errorf("Queue = %+v, want only Item 1", q)
	}
}
