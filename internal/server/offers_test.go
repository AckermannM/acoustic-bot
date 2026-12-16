package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// offerBody is a link request's answer when its Link job offers a
// playlist.
type offerBody struct {
	Offer *struct {
		Job      int64  `json:"job"`
		Kind     string `json:"kind"`
		Link     string `json:"link"`
		Playlist string `json:"playlist"`
		Items    int    `json:"items"`
		Count    int    `json:"count"`
		Skipped  int    `json:"skipped"`
	} `json:"offer"`
}

// offer asks c to queue the playlist link through route ("/streams" or
// "/downloads") on the Instance at base, and returns the offer.
func (h *host) offer(c *client, base, route, link string) offerBody {
	h.t.Helper()
	res := c.do(http.MethodPost, base+route, fmt.Sprintf(`{"url":%q,"queue":true}`, link))
	if res.Code != http.StatusOK {
		h.t.Fatalf("look up %s: status = %d, body %s", link, res.Code, res.Body)
	}
	got := decodeAs[offerBody](h.t, res)
	if got.Offer == nil {
		h.t.Fatalf("look up %s: answer %s, want an offer", link, res.Body)
	}
	return got
}

// queuePlaylist has c queue the playlist link through route, offered and
// confirmed, and returns the confirmation's answer.
func (h *host) queuePlaylist(c *client, base, route, link string) *httptest.ResponseRecorder {
	h.t.Helper()
	o := h.offer(c, base, route, link)
	res := c.do(http.MethodPost, fmt.Sprintf("%s%s/%d/confirm", base, route, o.Offer.Job), `{"queue":true}`)
	if res.Code != http.StatusOK && res.Code != http.StatusAccepted {
		h.t.Fatalf("confirm %s: status = %d, body %s", link, res.Code, res.Body)
	}
	return res
}

func TestAPlaylistLinkAnswersWithAnOfferAndQueuesNothing(t *testing.T) {
	h, l, base := newLinkHost(t)
	got := h.offer(h.owner, base, "/streams", "https://x/playlist").Offer
	if got.Kind != "stream" || got.Link != "https://x/playlist" || got.Playlist != "Road trip" || got.Items != 3 || got.Count != 3 || got.Job == 0 {
		t.Errorf("offer = %+v, want the Stream job's Road trip, 3 items, 3 to queue", got)
	}
	if q := h.streamed(base).Status.Queue; len(q) != 0 {
		t.Errorf("queue = %+v, want nothing before it is confirmed", q)
	}
	if l.started != 0 {
		t.Errorf("%d playlists carried on, want none", l.started)
	}
}

func TestASingleLinkPlaysWithoutAnOffer(t *testing.T) {
	h, _, base := newLinkHost(t)
	res := h.owner.do(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("play: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[offerBody](t, res); got.Offer != nil {
		t.Errorf("offer = %+v, want none", got.Offer)
	}
}

func TestOnlyWhoeverStartedALinkJobMayConfirmIt(t *testing.T) {
	h, _, base := newLinkHost(t)
	bob := h.streamer("bob")
	h.mustDo(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)
	o := h.offer(bob, base, "/streams", "https://x/playlist").Offer
	confirm := fmt.Sprintf("%s/streams/%d/confirm", base, o.Job)

	if res := h.owner.do(http.MethodPost, confirm, `{}`); res.Code != http.StatusForbidden {
		t.Errorf("an Owner confirms bob's job: status = %d, body %s; want 403", res.Code, res.Body)
	}
	if res := bob.do(http.MethodPost, fmt.Sprintf("%s/downloads/%d/confirm", base, o.Job), `{}`); res.Code != http.StatusForbidden && res.Code != http.StatusNotFound {
		t.Errorf("confirm a Stream job as a save: status = %d, body %s; want it refused", res.Code, res.Body)
	}
	if res := bob.do(http.MethodPost, base+"/streams/999/confirm", `{}`); res.Code != http.StatusNotFound {
		t.Errorf("confirm no job: status = %d, want 404", res.Code)
	}
	res := bob.do(http.MethodPost, confirm, `{"queue":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("bob confirms: status = %d, body %s", res.Code, res.Body)
	}
	if q := decodeAs[streamedBody](t, res).Status.Queue; len(q) != 3 || q[0].Track.Title != "Item 0" || q[0].By != "bob" {
		t.Errorf("queue = %+v, want the playlist's items as bob's Streams", q)
	}
	if res := bob.do(http.MethodPost, confirm, `{}`); res.Code != http.StatusNotFound {
		t.Errorf("confirm again: status = %d, want 404", res.Code)
	}
}

func TestConfirmingAPlaylistPlaysItsFirstItemNow(t *testing.T) {
	h, _, base := newLinkHost(t)
	o := h.offer(h.owner, base, "/streams", "https://x/playlist").Offer
	res := h.owner.do(http.MethodPost, fmt.Sprintf("%s/streams/%d/confirm", base, o.Job), `{}`)
	if res.Code != http.StatusOK {
		t.Fatalf("confirm: status = %d, body %s", res.Code, res.Body)
	}
	got := decodeAs[streamedBody](t, res).Status
	if got.Playing == nil || got.Playing.Title != "Item 0" || len(got.Queue) != 2 {
		t.Errorf("playing %+v, queue %+v; want Item 0 now and the others next", got.Playing, got.Queue)
	}
}

func TestCancellingAnOfferQueuesNothing(t *testing.T) {
	h, _, base := newLinkHost(t)
	events := h.events(h.owner)
	o := h.offer(h.owner, base, "/streams", "https://x/playlist").Offer
	var offered linkJobBody
	for offered.Phase != "offered" {
		offered = events.nextLinkJob()
	}
	if offered.ID != o.Job || offered.Playlist != "Road trip" || offered.Count != 3 {
		t.Errorf("offered event %+v, want job %d offering Road trip, 3 to queue", offered, o.Job)
	}
	if res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/link-jobs/%d/cancel", o.Job), ""); res.Code != http.StatusNoContent {
		t.Fatalf("cancel: status = %d, body %s", res.Code, res.Body)
	}
	if got := events.untilJobEnds(); got[len(got)-1].Phase != "cancelled" {
		t.Errorf("last event %+v, want cancelled", got[len(got)-1])
	}
	if res := h.owner.do(http.MethodPost, fmt.Sprintf("%s/streams/%d/confirm", base, o.Job), `{}`); res.Code != http.StatusNotFound {
		t.Errorf("confirm the cancelled offer: status = %d, want 404", res.Code)
	}
	if q := h.streamed(base).Status.Queue; len(q) != 0 {
		t.Errorf("queue = %+v, want nothing", q)
	}
}

func TestPlayAndSaveOffersAPlaylistAndSavesItOnceConfirmed(t *testing.T) {
	h, s, base := newSaveHost(t)
	h.mustDo(http.MethodPost, base+"/downloads", `{"url":"https://x/song"}`)
	o := h.offer(h.owner, base, "/downloads", "https://x/list").Offer
	if o.Kind != "save" || o.Playlist != "The List" || o.Items != 2 || o.Count != 2 {
		t.Errorf("offer = %+v, want the save job's The List, 2 items, 2 to save", o)
	}
	for _, did := range s.got() {
		if did != "download https://x/song for 1" && did != "download https://x/list for 1" {
			t.Errorf("before confirming, the saver did %q", did)
		}
	}
	if res := h.queuePlaylist(h.owner, base, "/downloads", "https://x/list"); res.Code != http.StatusAccepted {
		t.Errorf("confirm: status = %d, want 202: the save goes on in the background", res.Code)
	}
}
