package server_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// pendingStatus is an Instance's Queue and what plays, as the Queue page
// reads them, pending items marked.
type pendingStatus struct {
	Status struct {
		Playing *struct {
			ID      int64  `json:"id"`
			Title   string `json:"title"`
			Pending int64  `json:"pending"`
		} `json:"playing"`
		Buffering *struct {
			Reason string `json:"reason"`
		} `json:"buffering"`
		Queue []struct {
			Track struct {
				ID      int64  `json:"id"`
				Title   string `json:"title"`
				Pending int64  `json:"pending"`
			} `json:"track"`
		} `json:"queue"`
	} `json:"status"`
}

// savedJob is the job a confirmed playlist save answers with.
type savedJob struct {
	ID int64 `json:"id"`
}

func TestAConfirmedPlaylistSaveAnswersAtOnceAndQueuesItsItemsAsPending(t *testing.T) {
	h, s, base := newSaveHost(t)
	s.hold = make(chan struct{})
	events := h.events(h.owner)
	o := h.offer(h.owner, base, "/downloads", "https://x/list").Offer
	res := h.owner.do(http.MethodPost, fmt.Sprintf("%s/downloads/%d/confirm", base, o.Job), `{}`)
	if res.Code != http.StatusAccepted {
		t.Fatalf("confirm: status = %d, body %s; want 202 before anything is saved", res.Code, res.Body)
	}
	if got := decodeAs[struct{ Job savedJob }](t, res).Job; got.ID != o.Job {
		t.Errorf("answer = %+v, want job %d", got, o.Job)
	}

	var st pendingStatus
	deadline := time.Now().Add(5 * time.Second)
	for {
		st = decodeAs[pendingStatus](t, h.owner.do(http.MethodGet, base, ""))
		if st.Status.Playing != nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if p := st.Status.Playing; p == nil || p.Title != "Item 0" || p.Pending != o.Job {
		t.Fatalf("playing %+v, want Item 0, pending", p)
	}
	if b := st.Status.Buffering; b == nil || b.Reason != "downloading" {
		t.Errorf("buffering = %+v, want downloading", b)
	}
	if q := st.Status.Queue; len(q) != 1 || q[0].Track.Title != "Item 1" || q[0].Track.Pending != o.Job {
		t.Errorf("Queue = %+v, want Item 1, pending", q)
	}
	ps := decodeAs[[]struct {
		Name   string `json:"name"`
		Length int    `json:"length"`
	}](t, h.owner.do(http.MethodGet, "/api/v1/playlists", ""))
	if len(ps) != 1 || ps[0].Name != "The List" || ps[0].Length != 0 {
		t.Errorf("Playlists = %+v, want The List, empty, from the start", ps)
	}

	s.hold <- struct{}{}
	s.hold <- struct{}{}
	jobs := events.untilJobEnds()
	if last := jobs[len(jobs)-1]; last.Phase != "done" || last.Saved != 2 || last.Total != 2 || last.Playlist != "The List" {
		t.Errorf("the save ended %+v, want done, 2 of 2 saved", last)
	}
	st = decodeAs[pendingStatus](t, h.owner.do(http.MethodGet, base, ""))
	if p := st.Status.Playing; p == nil || p.ID == 0 || p.Pending != 0 {
		t.Errorf("playing %+v, want Item 0's Track", p)
	}
	if q := st.Status.Queue; len(q) != 1 || q[0].Track.ID == 0 || q[0].Track.Pending != 0 {
		t.Errorf("Queue = %+v, want Item 1's Track", q)
	}
}

func TestSwitchingDownloadingOffDropsASavesPendingItemsAndSaysWhy(t *testing.T) {
	h, s, base := newSaveHost(t)
	s.hold = make(chan struct{})
	s.waiting = make(chan int, 2)
	h.mustDo(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)
	events := h.events(h.owner)
	o := h.offer(h.owner, base, "/downloads", "https://x/list").Offer
	res := h.owner.do(http.MethodPost, fmt.Sprintf("%s/downloads/%d/confirm", base, o.Job), `{"queue":true}`)
	if res.Code != http.StatusAccepted {
		t.Fatalf("confirm: status = %d, body %s", res.Code, res.Body)
	}
	<-s.waiting // Item 0 downloads.
	if r := h.owner.setFeature("downloads", false); r.code != http.StatusOK {
		t.Fatalf("turn off: status = %d, body %s", r.code, r.msg)
	}
	// Item 0 downloads already, so it stays; Item 1 leaves at once.
	st := decodeAs[pendingStatus](t, h.owner.do(http.MethodGet, base, ""))
	if q := st.Status.Queue; len(q) != 1 || q[0].Track.Title != "Item 0" {
		t.Errorf("Queue = %+v, want only Item 0, which downloads", q)
	}
	s.hold <- struct{}{}
	jobs := events.untilJobEnds()
	if last := jobs[len(jobs)-1]; last.Phase != "done" || last.Saved != 1 || last.Stopped != 1 || last.Reason != downloadsOff {
		t.Errorf("the save ended %+v, want 1 saved, 1 not started, and why", last)
	}
	st = decodeAs[pendingStatus](t, h.owner.do(http.MethodGet, base, ""))
	if q := st.Status.Queue; len(q) != 1 || q[0].Track.ID == 0 {
		t.Errorf("Queue = %+v, want Item 0's Track", q)
	}
}

func TestASecondPlaylistSaveByTheSameUserIsRefusedNamingTheOneThatRuns(t *testing.T) {
	h, s, base := newSaveHost(t)
	s.hold = make(chan struct{})
	first := h.offer(h.owner, base, "/downloads", "https://x/list").Offer
	if res := h.owner.do(http.MethodPost, fmt.Sprintf("%s/downloads/%d/confirm", base, first.Job), `{}`); res.Code != http.StatusAccepted {
		t.Fatalf("confirm: status = %d, body %s", res.Code, res.Body)
	}
	defer h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/link-jobs/%d/cancel", first.Job), "")

	second := h.offer(h.owner, base, "/downloads", "https://x/list").Offer
	res := h.owner.do(http.MethodPost, fmt.Sprintf("%s/downloads/%d/confirm", base, second.Job), `{"queue":true}`)
	if res.Code != http.StatusConflict {
		t.Fatalf("second confirm: status = %d, body %s; want 409", res.Code, res.Body)
	}
	body := decodeAs[struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}](t, res)
	if want := "You're already saving The List (0 of 2); cancel it or wait."; body.Error != want || body.Code != "already-saving" {
		t.Errorf("refusal = %+v, want %q, already-saving", body, want)
	}
}
