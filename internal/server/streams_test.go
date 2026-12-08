package server_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/server"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// links is a fake server.Links: "https://x/mix" is a playlist of three,
// "https://x/none" is refused as no Egress would take it, any other link
// is one Stream named after it.
type links struct {
	mu    sync.Mutex
	asked []int64
}

func (l *links) Resolve(_ context.Context, link string, user int64) ([]instance.Track, error) {
	l.mu.Lock()
	l.asked = append(l.asked, user)
	l.mu.Unlock()
	switch link {
	case "https://x/none":
		return nil, egress.ErrNoEgress
	case "https://x/mix":
		var out []instance.Track
		for i := range 3 {
			out = append(out, instance.Track{Stream: true, URL: fmt.Sprintf("https://x/%d", i), Title: fmt.Sprintf("Item %d", i), Requester: user})
		}
		return out, nil
	}
	return []instance.Track{{Stream: true, URL: link, Title: strings.TrimPrefix(link, "https://x/"), Requester: user}}, nil
}

func (l *links) users() []int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]int64(nil), l.asked...)
}

// newPlatform is a fake Voice server with a few channels.
func newPlatform() *voicetest.Platform {
	return &voicetest.Platform{Channels: []voice.Channel{
		{ID: "1", Name: "Spacer", Path: "Spacer"},
		{ID: "2", Name: "Music", Path: "Music"},
		{ID: "3", ParentID: "2", Name: "Lounge", Path: "Music/Lounge"},
	}}
}

// newLinkHost is a Host that plays links with a fake, and an Instance on
// it, connected.
func newLinkHost(t *testing.T) (*host, *links, string) {
	t.Helper()
	db := openStore(t)
	l := &links{}
	o := options(t, db)
	o.Links = l
	h := startHost(t, db, newPlatform(), o, nil)
	if res := h.owner.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	in := h.create(loungeJSON)
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.mustDo(http.MethodPost, base+"/connect", "")
	h.waitFor(in.ID, "connected")
	return h, l, base
}

type streamedBody struct {
	Status struct {
		Playing *struct {
			Title  string `json:"title"`
			Stream bool   `json:"stream"`
		} `json:"playing"`
		Queue []struct {
			Track struct {
				Title  string `json:"title"`
				Stream bool   `json:"stream"`
			} `json:"track"`
			By string `json:"by"`
		} `json:"queue"`
	} `json:"status"`
}

func TestPlayPlaysALinkNowAndQueueAddsIt(t *testing.T) {
	h, l, base := newLinkHost(t)

	res := h.owner.do(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("play: status = %d, body %s", res.Code, res.Body)
	}
	got := decodeAs[streamedBody](t, res)
	if p := got.Status.Playing; p == nil || !p.Stream || p.Title != "song" {
		t.Errorf("playing %+v, want the Stream", p)
	}
	res = h.owner.do(http.MethodPost, base+"/streams", `{"url":"https://x/mix","queue":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("queue: status = %d, body %s", res.Code, res.Body)
	}
	got = decodeAs[streamedBody](t, res)
	if q := got.Status.Queue; len(q) != 3 || q[0].Track.Title != "Item 0" || !q[2].Track.Stream || q[0].By != "alice" {
		t.Errorf("queue = %+v, want the playlist's items as alice's Streams", q)
	}
	if u := l.users(); len(u) != 2 || u[0] == 0 {
		t.Errorf("asked for %v, want alice", u)
	}
}

func TestPlayingALinkNeedsStreamFromLinksAndControlOnTheInstance(t *testing.T) {
	h, l, base := newLinkHost(t)
	for i, perms := range [][]string{{"links.stream"}, {"playback.control"}, {"links.stream", "playback.control"}} {
		name := strings.Join(perms, " and ")
		res := h.owner.do(http.MethodPost, "/api/v1/roles", mustJSON(map[string]any{"name": fmt.Sprintf("Role %d", i), "permissions": perms}))
		if res.Code != http.StatusCreated {
			t.Fatalf("create Role: status = %d, body %s", res.Code, res.Body)
		}
		role := decodeAs[roleBody](t, res)
		c, u := h.addUser(fmt.Sprintf("user%d", i))
		h.grant(toUser(role, u))
		want := http.StatusForbidden
		if len(perms) == 2 {
			want = http.StatusOK
		}
		if res := c.do(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`); res.Code != want {
			t.Errorf("with %s: status = %d, want %d (body %s)", name, res.Code, want, res.Body)
		}
	}
	if n := len(l.users()); n != 1 {
		t.Errorf("%d links looked up, want only the one allowed", n)
	}
}

func TestARefusedLinkSaysWhy(t *testing.T) {
	h, _, base := newLinkHost(t)
	res := h.owner.do(http.MethodPost, base+"/streams", `{"url":"https://x/none"}`)
	if res.Code != http.StatusUnprocessableEntity || !strings.Contains(res.Body.String(), "no egress available to you") {
		t.Errorf("status = %d, body %s; want 422 saying why", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPost, base+"/streams", `{}`); res.Code != http.StatusBadRequest {
		t.Errorf("no link: status = %d, want 400", res.Code)
	}
}

func TestTheStreamCacheLimitsAreAHostSetting(t *testing.T) {
	h := newHost(t)
	res := h.owner.do(http.MethodGet, "/api/v1/settings/stream-cache", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"maxAgeDays":7`) || !strings.Contains(res.Body.String(), `"maxGB":5`) {
		t.Fatalf("default: status = %d, body %s; want 7 days, 5 GB", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/stream-cache", `{"maxAgeDays":2,"maxGB":1.5}`); res.Code != http.StatusOK {
		t.Fatalf("set: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodGet, "/api/v1/settings/stream-cache", ""); !strings.Contains(res.Body.String(), `"maxAgeDays":2`) || !strings.Contains(res.Body.String(), `"maxGB":1.5`) {
		t.Errorf("after set: body %s", res.Body)
	}
	for _, bad := range []string{`{"maxAgeDays":0,"maxGB":1}`, `{"maxAgeDays":1,"maxGB":0}`, `{"maxAgeDays":-1,"maxGB":1}`} {
		if res := h.owner.do(http.MethodPut, "/api/v1/settings/stream-cache", bad); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", bad, res.Code)
		}
	}
	bob, u := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), u))
	if res := bob.do(http.MethodPut, "/api/v1/settings/stream-cache", `{"maxAgeDays":1,"maxGB":1}`); res.Code != http.StatusForbidden {
		t.Errorf("a Listener sets the limits: status = %d, want 403", res.Code)
	}
}

// TestNoRouteReturnsAudio requests every route as an Owner, with a Track
// in the Library and a Stream in its cache, and checks that none answers
// with audio (PRD 3.1).
func TestNoRouteReturnsAudio(t *testing.T) {
	db := openStore(t)
	o := options(t, db)
	cacheDir := t.TempDir()
	const cached = "STREAM-CACHE-AUDIO-BYTES"
	if err := os.WriteFile(filepath.Join(cacheDir, strings.Repeat("a", 64)), []byte(cached), 0o600); err != nil {
		t.Fatal(err)
	}
	o.Links = &links{}
	h := startHost(t, db, newPlatform(), o, nil)
	if res := h.owner.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	const track = "TRACK-AUDIO-BYTES"
	h.owner.upload(upload{"song.mp3", track})
	h.create(loungeJSON)
	for pattern, need := range server.RouteNeeds(o) {
		if need == "egress" || strings.Contains(pattern, "/events") {
			continue
		}
		method, target := routeRequest(pattern)
		res := h.owner.do(method, target, "")
		body, _ := io.ReadAll(res.Body)
		ct := res.Header().Get("Content-Type")
		if strings.HasPrefix(ct, "audio/") || strings.HasPrefix(ct, "video/") || ct == "application/octet-stream" {
			t.Errorf("%s answers with %s", pattern, ct)
		}
		if strings.Contains(string(body), cached) || strings.Contains(string(body), track) {
			t.Errorf("%s answers with audio bytes", pattern)
		}
	}
}
