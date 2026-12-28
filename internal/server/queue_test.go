package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type queueItemBody struct {
	ID    int64 `json:"id"`
	Track struct {
		ID      int64  `json:"id"`
		Title   string `json:"title"`
		Station bool   `json:"station"`
	} `json:"track"`
	AddedBy int64  `json:"addedBy"`
	By      string `json:"by"`
}

type queueStatus struct {
	Status struct {
		Playing *struct {
			ID int64 `json:"id"`
		} `json:"playing"`
		Queue []queueItemBody `json:"queue"`
	} `json:"status"`
}

func (h *host) queue(id int64) []queueItemBody {
	h.t.Helper()
	res := h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/instances/%d", id), "")
	return decodeAs[queueStatus](h.t, res).Status.Queue
}

func titles(q []queueItemBody) string {
	var out []string
	for _, it := range q {
		out = append(out, it.Track.Title)
	}
	return strings.Join(out, ",")
}

// connectedWithTracks returns a connected Instance's base path and the IDs
// of Tracks titled by names.
func (h *host) connectedWithTracks(names ...string) (int64, string, map[string]int64) {
	h.t.Helper()
	ids := map[string]int64{}
	for _, n := range names {
		_, tracks, _ := h.owner.upload(upload{n + ".mp3", "music " + n})
		ids[n] = tracks[0].ID
	}
	in := h.create(loungeJSON)
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.owner.do(http.MethodPost, base+"/connect", "")
	h.waitFor(in.ID, "connected")
	return in.ID, base, ids
}

func trackJSON(id int64) string { return fmt.Sprintf(`{"trackId":%d}`, id) }

func TestTracksAreQueuedAtTheEndOrAtTheFront(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A", "B", "C", "D")

	for _, n := range []string{"A", "B", "C"} {
		if res := h.owner.do(http.MethodPost, base+"/queue", trackJSON(tr[n])); res.Code != http.StatusOK {
			t.Fatalf("queue %s: status = %d, body %s", n, res.Code, res.Body)
		}
	}
	res := h.owner.do(http.MethodPost, base+"/queue/front", trackJSON(tr["D"]))
	if res.Code != http.StatusOK {
		t.Fatalf("queue at front: status = %d, body %s", res.Code, res.Body)
	}
	st := decodeAs[queueStatus](t, res).Status
	if st.Playing == nil || st.Playing.ID != tr["A"] || titles(st.Queue) != "D,B,C" {
		t.Errorf("playing %+v, queue %s; want A playing, D,B,C queued", st.Playing, titles(st.Queue))
	}
	if it := st.Queue[0]; it.By != "alice" || it.AddedBy == 0 {
		t.Errorf("item = %+v, want added by alice", it)
	}
	if res := h.owner.do(http.MethodPost, base+"/queue", `{"trackId":999}`); res.Code != http.StatusNotFound {
		t.Errorf("queue a missing Track: status = %d, want 404", res.Code)
	}

	if res := h.owner.do(http.MethodPost, base+"/next", ""); res.Code != http.StatusOK {
		t.Fatalf("next: status = %d", res.Code)
	}
	if q := h.queue(id); titles(q) != "B,C" {
		t.Errorf("after next: queue %s, want B,C", titles(q))
	}
}

func TestOnlyPlaybackControlQueuesAndItManagesAnyItem(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A", "B", "C")
	bob, bobUser := h.addUser("bob")
	carol, carolUser := h.addUser("carol")
	h.grant(toUser(h.role("Listener"), bobUser))
	h.grant(toUser(h.role("Curator"), carolUser))

	// Without playback control, queueing while idle would start music bob can't stop.
	if res := bob.do(http.MethodPost, base+"/queue", trackJSON(tr["A"])); res.Code != http.StatusForbidden {
		t.Errorf("Listener queues: status = %d, want 403", res.Code)
	}
	if res := bob.do(http.MethodPost, base+"/queue/front", trackJSON(tr["A"])); res.Code != http.StatusForbidden {
		t.Errorf("Listener adds to the front: status = %d, want 403", res.Code)
	}
	if p := h.playback(id).Status.Playing; p != nil {
		t.Errorf("a Listener started %+v playing", p)
	}

	h.owner.do(http.MethodPost, base+"/queue", trackJSON(tr["A"]))
	h.owner.do(http.MethodPost, base+"/queue", trackJSON(tr["B"]))
	if res := carol.do(http.MethodPost, base+"/queue/front", trackJSON(tr["C"])); res.Code != http.StatusOK {
		t.Fatalf("Curator adds to the front: status = %d", res.Code)
	}
	q := h.queue(id)
	carols, alices := q[0], q[1]

	if res := bob.do(http.MethodPost, fmt.Sprintf("%s/queue/%d/move", base, carols.ID), `{"position":2}`); res.Code != http.StatusForbidden {
		t.Errorf("Listener moves an item: status = %d, want 403", res.Code)
	}
	if res := bob.do(http.MethodDelete, fmt.Sprintf("%s/queue/%d", base, carols.ID), ""); res.Code != http.StatusForbidden {
		t.Errorf("Listener removes an item: status = %d, want 403", res.Code)
	}
	if res := carol.do(http.MethodPost, fmt.Sprintf("%s/queue/%d/move", base, alices.ID), `{"position":1}`); res.Code != http.StatusOK {
		t.Errorf("Curator moves another's item to the front: status = %d, body %s", res.Code, res.Body)
	}
	if got := titles(h.queue(id)); got != "B,C" {
		t.Errorf("after moving: %s, want B,C", got)
	}
	if res := carol.do(http.MethodDelete, fmt.Sprintf("%s/queue/%d", base, alices.ID), ""); res.Code != http.StatusOK {
		t.Errorf("Curator removes another's item: status = %d", res.Code)
	}
	if got := titles(h.queue(id)); got != "C" {
		t.Errorf("after removing: %s, want C", got)
	}
	if res := carol.do(http.MethodDelete, fmt.Sprintf("%s/queue/%d", base, alices.ID), ""); res.Code != http.StatusNotFound {
		t.Errorf("removing a gone item: status = %d, want 404", res.Code)
	}
}

func TestPlaysAreCountedPerTrack(t *testing.T) {
	h := newHost(t)
	_, base, tr := h.connectedWithTracks("A")
	h.owner.do(http.MethodPost, base+"/play", trackJSON(tr["A"]))
	h.owner.do(http.MethodPost, base+"/play", trackJSON(tr["A"]))

	deadline := time.Now().Add(5 * time.Second)
	for {
		res := h.owner.do(http.MethodGet, "/api/v1/tracks", "")
		var got []struct {
			PlayCount int64 `json:"playCount"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got[0].PlayCount == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("play count = %d, want 2", got[0].PlayCount)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestNowPlayingSettingsAreKept(t *testing.T) {
	h := newHost(t)
	in := h.create(loungeJSON)
	res := h.owner.do(http.MethodPatch, fmt.Sprintf("/api/v1/instances/%d", in.ID), `{"nowPlayingInChat":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("edit: status = %d", res.Code)
	}
	var got struct {
		Chat        bool `json:"nowPlayingInChat"`
		Description bool `json:"nowPlayingInDescription"`
	}
	if err := json.Unmarshal(h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/instances/%d", in.ID), "").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Chat || got.Description {
		t.Errorf("settings = %+v, want chat on, description off", got)
	}
}

func TestTheWebSocketTellsOfQueueChangesWithoutPolling(t *testing.T) {
	h := newHost(t)
	_, base, tr := h.connectedWithTracks("A", "B")
	srv := httptest.NewServer(h.h)
	t.Cleanup(srv.Close)

	conn, res, err := websocket.Dial(t.Context(), srv.URL+"/api/v1/events", nil)
	if err == nil {
		_ = conn.CloseNow()
	}
	if res == nil || res.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous dial: err %v, want 401", err)
	}
	if res != nil {
		res.Body.Close()
	}
	header := http.Header{"Cookie": {h.owner.cookie.String()}}
	conn, res, err = websocket.Dial(t.Context(), srv.URL+"/api/v1/events", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != nil {
		res.Body.Close()
	}
	defer func() { _ = conn.CloseNow() }()

	type instanceEvent struct {
		queueStatus
		Permissions []string `json:"permissions"`
	}
	type event struct {
		Type      string          `json:"type"`
		Instances []instanceEvent `json:"instances"`
		Instance  instanceEvent   `json:"instance"`
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	read := func() event {
		t.Helper()
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var e event
		if err := json.Unmarshal(data, &e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	if e := read(); e.Type != "instances" || len(e.Instances) != 1 {
		t.Fatalf("first event = %+v, want every Instance", e)
	}

	h.owner.do(http.MethodPost, base+"/queue", trackJSON(tr["A"]))
	h.owner.do(http.MethodPost, base+"/queue", trackJSON(tr["B"]))
	for {
		e := read()
		if e.Type != "instance" {
			t.Fatalf("event type = %q, want instance", e.Type)
		}
		if len(e.Instance.Permissions) == 0 {
			t.Error("the event doesn't say what the User may do on the Instance")
		}
		if titles(e.Instance.Status.Queue) == "B" {
			return
		}
	}
}

type timeline struct {
	Status struct {
		Playing *struct {
			ID int64 `json:"id"`
		} `json:"playing"`
		Position   *int64     `json:"position"`
		PositionAt *time.Time `json:"positionAt"`
		Paused     *bool      `json:"paused"`
		Duration   *int64     `json:"duration"`
	} `json:"status"`
}

func TestTheTimelineIsInTheStatusAndOnTheWebSocketWithoutATimer(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A")
	srv := httptest.NewServer(h.h)
	t.Cleanup(srv.Close)
	header := http.Header{"Cookie": {h.owner.cookie.String()}}
	conn, res, err := websocket.Dial(t.Context(), srv.URL+"/api/v1/events", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != nil {
		res.Body.Close()
	}
	defer func() { _ = conn.CloseNow() }()
	read := func(ctx context.Context) (struct {
		Type     string   `json:"type"`
		Instance timeline `json:"instance"`
	}, error) {
		var e struct {
			Type     string   `json:"type"`
			Instance timeline `json:"instance"`
		}
		_, data, err := conn.Read(ctx)
		if err != nil {
			return e, err
		}
		return e, json.Unmarshal(data, &e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := read(ctx); err != nil {
		t.Fatal(err)
	}

	h.owner.do(http.MethodPost, base+"/play", trackJSON(tr["A"]))
	for {
		e, err := read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		st := e.Instance.Status
		if st.Playing == nil {
			continue
		}
		if st.Position == nil || st.PositionAt == nil || st.Paused == nil || *st.Paused || st.Duration == nil || *st.Duration != 3000 {
			t.Errorf("event status = %+v, want a position, not paused, 3000 ms long", st)
		}
		break
	}

	time.Sleep(300 * time.Millisecond)
	got := decodeAs[timeline](t, h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/instances/%d", id), "")).Status
	if got.Position == nil || *got.Position <= 0 || got.PositionAt == nil || time.Since(*got.PositionAt) > time.Second || *got.Duration != 3000 {
		t.Errorf("GET status = %+v, want a position measured just now, 3000 ms long", got)
	}

	quiet, stop := context.WithTimeout(t.Context(), 1500*time.Millisecond)
	defer stop()
	if e, err := read(quiet); err == nil {
		t.Errorf("an event came while nothing changed: %+v", e)
	}
}

func TestAFolderPlaysNowGoesNextOrJoinsTheQueueInTreeOrder(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("X")
	rock := h.owner.folder("Rock", 0)
	sub := h.owner.folder("Sub", rock.ID)
	h.owner.uploadTo(rock.ID, upload{"B.mp3", "b"}, upload{"A.mp3", "a"})
	h.owner.uploadTo(sub.ID, upload{"S.mp3", "s"})
	folder := mustJSON(map[string]any{"folderId": rock.ID})

	if res := h.owner.do(http.MethodPost, base+"/queue", trackJSON(tr["X"])); res.Code != http.StatusOK {
		t.Fatalf("queue X: status = %d", res.Code)
	}
	if res := h.owner.do(http.MethodPost, base+"/queue", folder); res.Code != http.StatusOK {
		t.Fatalf("queue the folder: status = %d, body %s", res.Code, res.Body)
	}
	if got := titles(h.queue(id)); got != "S,A,B" {
		t.Errorf("after Add to Queue: %s, want S,A,B", got)
	}
	if res := h.owner.do(http.MethodPost, base+"/queue/front", folder); res.Code != http.StatusOK {
		t.Fatalf("queue the folder at the front: status = %d", res.Code)
	}
	if got := titles(h.queue(id)); got != "S,A,B,S,A,B" {
		t.Errorf("after Play next: %s, want S,A,B,S,A,B", got)
	}
	res := h.owner.do(http.MethodPost, base+"/play", folder)
	if res.Code != http.StatusOK {
		t.Fatalf("play the folder now: status = %d", res.Code)
	}
	st := decodeAs[queueStatus](t, res).Status
	if st.Playing == nil || st.Playing.ID == tr["X"] || titles(st.Queue) != "A,B,S,A,B,S,A,B" {
		t.Errorf("after Play now: playing %+v, queue %s; want S playing, A,B ahead of the rest", st.Playing, titles(st.Queue))
	}
	empty := h.owner.folder("Empty", 0)
	if res := h.owner.do(http.MethodPost, base+"/queue", mustJSON(map[string]any{"folderId": empty.ID})); res.Code != http.StatusBadRequest {
		t.Errorf("queue an empty folder: status = %d, want 400", res.Code)
	}
	if res := h.owner.do(http.MethodPost, base+"/queue", `{"folderId":999}`); res.Code != http.StatusNotFound {
		t.Errorf("queue a missing folder: status = %d, want 404", res.Code)
	}
}

func TestClearingTheQueueNeedsPlaybackControlAndKeepsTheTrackPlaying(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A", "B", "C")
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), bobUser))
	for _, n := range []string{"A", "B", "C"} {
		h.owner.do(http.MethodPost, base+"/queue", trackJSON(tr[n]))
	}

	if res := bob.do(http.MethodDelete, base+"/queue", ""); res.Code != http.StatusForbidden {
		t.Errorf("Listener clears the Queue: status = %d, want 403", res.Code)
	}
	if got := titles(h.queue(id)); got != "B,C" {
		t.Fatalf("after a refused clear: %s, want B,C", got)
	}

	res := h.owner.do(http.MethodDelete, base+"/queue", "")
	if res.Code != http.StatusOK {
		t.Fatalf("clear: status = %d, body %s", res.Code, res.Body)
	}
	type cleared struct {
		Removed  int         `json:"removed"`
		Instance queueStatus `json:"instance"`
	}
	got := decodeAs[cleared](t, res)
	if got.Removed != 2 || len(got.Instance.Status.Queue) != 0 {
		t.Errorf("clear answered %+v, want 2 removed and an empty Queue", got)
	}
	if p := h.playback(id).Status.Playing; p == nil || p.Title != "A" {
		t.Errorf("after clearing: playing %+v, want A playing on", p)
	}
	if got := decodeAs[cleared](t, h.owner.do(http.MethodDelete, base+"/queue", "")); got.Removed != 0 {
		t.Errorf("clearing an empty Queue removed %d, want 0", got.Removed)
	}
}

func TestSwitchingNowPlayingInTheDescriptionOffClearsItWhileATrackPlays(t *testing.T) {
	h := newHost(t)
	_, base, tr := h.connectedWithTracks("A")
	h.owner.do(http.MethodPatch, base, `{"nowPlayingInDescription":true}`)
	h.owner.do(http.MethodPost, base+"/play", trackJSON(tr["A"]))
	session := h.platform.Live()[0]
	waitForDescription := func(ok func(string) bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(session.Description()); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("description = %q", session.Description())
			}
		}
	}
	waitForDescription(func(d string) bool { return d != "" })
	if res := h.owner.do(http.MethodPatch, base, `{"nowPlayingInDescription":false}`); res.Code != http.StatusOK {
		t.Fatalf("edit: status = %d", res.Code)
	}
	waitForDescription(func(d string) bool { return d == "" })
}
