package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// connectAnother connects a second Instance, on a Voice server host of
// its own so that it needn't wait its turn, and returns its ID and base
// path.
func (h *host) connectAnother() (int64, string) {
	h.t.Helper()
	in := h.create(strings.Replace(loungeJSON, "ts.example.org", "ts2.example.org", 1))
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.owner.do(http.MethodPost, base+"/connect", "")
	h.waitFor(in.ID, "connected")
	return in.ID, base
}

// mustDo sends a request as the Owner and fails the test unless it
// succeeds.
func (h *host) mustDo(method, target, body string) {
	h.t.Helper()
	if res := h.owner.do(method, target, body); res.Code >= 300 {
		h.t.Fatalf("%s %s: status = %d, body %s", method, target, res.Code, res.Body)
	}
}

// gated is audio that plays, silently, until it is closed.
type gated struct {
	end  chan struct{}
	once sync.Once
}

func (g *gated) Read([]byte) (int, error) {
	<-g.end
	return 0, io.EOF
}

func (g *gated) Close() error {
	g.once.Do(func() { close(g.end) })
	return nil
}

// gates decodes every Track as gated audio, so that a test ends Tracks
// when it likes.
type gates struct {
	mu  sync.Mutex
	all []*gated
}

func (gs *gates) decode(string, time.Duration) (io.ReadCloser, error) {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	g := &gated{end: make(chan struct{})}
	gs.all = append(gs.all, g)
	return g, nil
}

// endLatest ends the audio decoded last.
func (gs *gates) endLatest() {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	gs.all[len(gs.all)-1].Close()
}

// waitPlaying polls the Instance until it plays the Track with that ID.
func (h *host) waitPlaying(id, track int64) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		p := h.get(id).Status.Playing
		if p != nil && p.ID == track {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("plays %+v, want Track %d", p, track)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestATrackDeletedWhilePlayingPlaysToItsEndThenTheInstanceMovesOn(t *testing.T) {
	g := &gates{}
	h := newHostDecoding(t, g.decode)
	id, base, tr := h.connectedWithTracks("A", "B")
	h.mustDo(http.MethodPost, base+"/play", trackJSON(tr["A"]))
	h.mustDo(http.MethodPost, base+"/queue", trackJSON(tr["B"]))
	// Repeat one can't start A again either.
	h.mustDo(http.MethodPut, base+"/repeat", `{"mode":"one"}`)

	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/tracks/%d", tr["A"]), "")
	if p := h.get(id).Status.Playing; p == nil || p.ID != tr["A"] {
		t.Fatalf("after the delete: playing %+v, want A playing on", p)
	}

	g.endLatest()
	h.waitPlaying(id, tr["B"])
	if q := h.queue(id); len(q) != 0 {
		t.Errorf("queue = %s, want empty", titles(q))
	}
}

func TestPreviousNeverPutsADeletedTrackBackInTheQueue(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("X", "A", "B")
	h.mustDo(http.MethodPost, base+"/play", trackJSON(tr["X"]))
	h.mustDo(http.MethodPost, base+"/play", trackJSON(tr["A"]))
	h.mustDo(http.MethodPost, base+"/queue", trackJSON(tr["B"]))
	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/tracks/%d", tr["A"]), "")

	h.mustDo(http.MethodPost, base+"/previous", "")
	if p := h.get(id).Status.Playing; p == nil || p.ID != tr["X"] {
		t.Errorf("after previous: playing %+v, want X", p)
	}
	if q := h.queue(id); titles(q) != "B" {
		t.Errorf("after previous: queue %s, want B alone, without the deleted A", titles(q))
	}
}

func TestADeletedTrackLeavesEveryQueueAndPlayHistory(t *testing.T) {
	h := newHost(t)
	one, oneBase, tr := h.connectedWithTracks("A", "B", "C")
	two, twoBase := h.connectAnother()

	// One played A, then B, and has C and A queued.
	h.mustDo(http.MethodPost, oneBase+"/play", trackJSON(tr["A"]))
	h.mustDo(http.MethodPost, oneBase+"/play", trackJSON(tr["B"]))
	h.mustDo(http.MethodPost, oneBase+"/queue", trackJSON(tr["C"]))
	h.mustDo(http.MethodPost, oneBase+"/queue", trackJSON(tr["A"]))
	// Two plays A and has it queued twice more.
	for range 3 {
		h.mustDo(http.MethodPost, twoBase+"/queue", trackJSON(tr["A"]))
	}

	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/tracks/%d", tr["A"]), "")

	if q := h.queue(one); titles(q) != "C" {
		t.Errorf("one's Queue = %s, want C", titles(q))
	}
	if q := h.queue(two); len(q) != 0 {
		t.Errorf("two's Queue = %s, want empty", titles(q))
	}
	if p := h.get(two).Status.Playing; p == nil || p.ID != tr["A"] {
		t.Errorf("two plays %+v, want A playing on to its end", p)
	}

	// Going back on one finds no A in its play history: B, the only Track
	// left in it, starts again.
	res := h.owner.do(http.MethodPost, oneBase+"/previous", "")
	if res.Code != http.StatusOK {
		t.Fatalf("previous: status = %d, body %s", res.Code, res.Body)
	}
	if st := decodeAs[queueStatus](t, res).Status; st.Playing == nil || st.Playing.ID != tr["B"] || titles(st.Queue) != "C" {
		t.Errorf("after previous: playing %+v, queue %s; want B playing, C queued", st.Playing, titles(st.Queue))
	}
}

// named is an Instance's status with the names of what plays and is
// queued.
type named struct {
	Status struct {
		Playing *struct {
			ID     int64  `json:"id"`
			Title  string `json:"title"`
			Artist string `json:"artist"`
		} `json:"playing"`
		Queue []struct {
			Track struct {
				Title  string `json:"title"`
				Artist string `json:"artist"`
			} `json:"track"`
		} `json:"queue"`
	} `json:"status"`
}

// names is "Artist – Title" of what plays, then of each queued item.
func (n named) names() string {
	var out []string
	if p := n.Status.Playing; p != nil {
		out = append(out, p.Artist+" – "+p.Title)
	}
	for _, it := range n.Status.Queue {
		out = append(out, it.Track.Artist+" – "+it.Track.Title)
	}
	return strings.Join(out, ", ")
}

func TestAnEditReachesQueuedPlayingAndPlayedCopies(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("X", "A", "B")
	h.mustDo(http.MethodPost, base+"/play", trackJSON(tr["X"]))
	h.mustDo(http.MethodPost, base+"/play", trackJSON(tr["A"]))
	h.mustDo(http.MethodPost, base+"/queue", trackJSON(tr["B"]))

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
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}

	edit := func(track int64, body string) {
		t.Helper()
		h.mustDo(http.MethodPatch, fmt.Sprintf("/api/v1/tracks/%d", track), body)
	}
	edit(tr["A"], `{"title":"Black Dog","artist":"Led Zeppelin"}`)
	edit(tr["B"], `{"artist":"Zed"}`)
	edit(tr["X"], `{"title":"Ex"}`)

	const want = "Led Zeppelin – Black Dog, Zed – B"
	if got := decodeAs[named](t, h.owner.do(http.MethodGet, base, "")).names(); got != want {
		t.Errorf("the API shows %q, want %q", got, want)
	}
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("no WebSocket event with the new names: %v", err)
		}
		var e struct {
			Type     string `json:"type"`
			Instance named  `json:"instance"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			t.Fatal(err)
		}
		if e.Type == "instance" && e.Instance.names() == want {
			break
		}
	}

	// The play history has the new name too.
	h.mustDo(http.MethodPost, base+"/previous", "")
	if p := h.get(id).Status.Playing; p == nil || p.Title != "Ex" {
		t.Errorf("after previous: playing %+v, want X as Ex", p)
	}
}
