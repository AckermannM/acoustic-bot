package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// linkJobBody is a Link job as the events stream shows it.
type linkJobBody struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Link  string `json:"link"`
	Phase string `json:"phase"`
	Item  string `json:"item"`
	Error string `json:"error"`
	// Playlist and Count are what an offered job offers.
	Playlist string `json:"playlist"`
	Count    int    `json:"count"`
	// Saved, Failed and Stopped of Total are how far a playlist save got,
	// and Reason why items weren't started.
	Saved   int    `json:"saved"`
	Failed  int    `json:"failed"`
	Stopped int    `json:"stopped"`
	Total   int    `json:"total"`
	Reason  string `json:"reason"`
}

// jobEvent is an event on /api/v1/events as the Queue page reads it.
type jobEvent struct {
	Type     string       `json:"type"`
	Job      *linkJobBody `json:"job"`
	Instance *struct {
		Status struct {
			Playing *struct {
				Title string `json:"title"`
			} `json:"playing"`
		} `json:"status"`
	} `json:"instance"`
}

func (s *eventStream) nextJob() jobEvent {
	s.t.Helper()
	_, data, err := s.conn.Read(s.ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	var e jobEvent
	if err := json.Unmarshal(data, &e); err != nil {
		s.t.Fatal(err)
	}
	return e
}

// untilJobEnds reads the Link job events up to the one in which a job
// ends, and returns every one read.
func (s *eventStream) untilJobEnds() []linkJobBody {
	s.t.Helper()
	var out []linkJobBody
	for {
		e := s.nextJob()
		if e.Type != "linkJob" {
			continue
		}
		out = append(out, *e.Job)
		switch e.Job.Phase {
		case "done", "failed", "cancelled":
			return out
		}
	}
}

// untilPlaying reads up to the "instance" event in which title plays,
// failing on any Link job event on the way.
func (s *eventStream) untilPlaying(title string) {
	s.t.Helper()
	for {
		e := s.nextJob()
		if e.Type == "linkJob" {
			s.t.Fatalf("heard of Link job %+v", *e.Job)
		}
		if e.Instance != nil && e.Instance.Status.Playing != nil && e.Instance.Status.Playing.Title == title {
			return
		}
	}
}

// nextLinkJob reads up to the next Link job event and returns its job.
func (s *eventStream) nextLinkJob() linkJobBody {
	s.t.Helper()
	for {
		if e := s.nextJob(); e.Type == "linkJob" {
			return *e.Job
		}
	}
}

// streamer adds a User who may play links on every Instance.
func (h *host) streamer(name string) *client {
	h.t.Helper()
	res := h.owner.do(http.MethodPost, "/api/v1/roles", mustJSON(map[string]any{"name": "Streamer " + name, "permissions": []string{"links.stream", "playback.control"}}))
	if res.Code != http.StatusCreated {
		h.t.Fatalf("create Role: status = %d, body %s", res.Code, res.Body)
	}
	c, u := h.addUser(name)
	h.grant(toUser(decodeAs[roleBody](h.t, res), u))
	return c
}

func TestALinkJobsPhasesReachItsOwnerOnTheEventsStreamAndNobodyElse(t *testing.T) {
	h, _, base := newLinkHost(t)
	bob := h.streamer("bob")
	alice := h.events(h.owner)
	others := h.events(bob)
	app := h.events(h.app(h.owner.personalToken("Remote", []string{"playback:read"}).Token))

	if res := h.owner.do(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`); res.Code != http.StatusOK {
		t.Fatalf("play: status = %d, body %s", res.Code, res.Body)
	}

	got := alice.untilJobEnds()
	var phases []string
	for _, j := range got {
		phases = append(phases, j.Phase)
		if j.ID != got[0].ID || j.Kind != "stream" || j.Link != "https://x/song" {
			t.Errorf("event %+v, want the one Stream job for https://x/song", j)
		}
	}
	if fmt.Sprint(phases) != "[starting reading fetching done]" {
		t.Errorf("phases = %v, want starting, reading, fetching, done", phases)
	}
	if got[2].Item != "song" {
		t.Errorf("fetching %+v, want it to name the item", got[2])
	}
	others.untilPlaying("song")
	app.untilPlaying("song")
}

func TestALinkJobIsCancelledByItsOwnerOrAnOwnerAndNobodyElse(t *testing.T) {
	h, l, base := newLinkHost(t)
	l.resolving = func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	bob := h.streamer("bob")
	carol := h.streamer("carol")
	events := h.events(bob)

	play := func() chan *httptest.ResponseRecorder {
		answer := make(chan *httptest.ResponseRecorder, 1)
		go func() { answer <- bob.do(http.MethodPost, base+"/streams", `{"url":"https://x/slow"}`) }()
		return answer
	}

	answer := play()
	job := events.nextLinkJob()
	cancel := fmt.Sprintf("/api/v1/link-jobs/%d/cancel", job.ID)
	if res := carol.do(http.MethodPost, cancel, ""); res.Code != http.StatusForbidden {
		t.Errorf("carol cancels bob's job: status = %d, body %s; want 403", res.Code, res.Body)
	}
	if res := bob.do(http.MethodPost, "/api/v1/link-jobs/999/cancel", ""); res.Code != http.StatusNotFound {
		t.Errorf("cancel a job that doesn't run: status = %d, want 404", res.Code)
	}
	if res := bob.do(http.MethodPost, cancel, ""); res.Code != http.StatusNoContent {
		t.Fatalf("bob cancels his job: status = %d, body %s; want 204", res.Code, res.Body)
	}
	if res := <-answer; res.Code != http.StatusConflict || decode(t, res)["code"] != "link-job-cancelled" {
		t.Errorf("the cancelled request: status = %d, body %s; want 409 link-job-cancelled", res.Code, res.Body)
	}
	if got := events.untilJobEnds(); got[len(got)-1].Phase != "cancelled" {
		t.Errorf("last event %+v, want cancelled", got[len(got)-1])
	}

	answer = play()
	job = events.nextLinkJob()
	if res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/link-jobs/%d/cancel", job.ID), ""); res.Code != http.StatusNoContent {
		t.Errorf("an Owner cancels bob's job: status = %d, body %s; want 204", res.Code, res.Body)
	}
	if res := <-answer; res.Code != http.StatusConflict {
		t.Errorf("the cancelled request: status = %d, want 409", res.Code)
	}
}
