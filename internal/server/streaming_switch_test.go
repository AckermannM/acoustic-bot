package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/server"
)

const streamingOff = "An Owner turned off streaming links in Host settings."

func TestWithStreamingOffNobodyPlaysALinkNotEvenAnOwner(t *testing.T) {
	h, l, base := newLinkHost(t)
	if r := h.owner.setFeature("streaming", false); r.code != http.StatusOK {
		t.Fatalf("turn off: status = %d, body %s", r.code, r.msg)
	}
	res := h.owner.do(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)
	if res.Code != http.StatusConflict || decode(t, res)["error"] != streamingOff {
		t.Errorf("Owner plays a link: status = %d, body %s, want 409 %q", res.Code, res.Body, streamingOff)
	}
	// The switch comes before the Permission.
	bob, _ := h.addUser("bob")
	if res := bob.do(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`); res.Code != http.StatusConflict {
		t.Errorf("bob without the Permissions: status = %d, want 409", res.Code)
	}
	if n := len(l.users()); n != 0 {
		t.Errorf("%d links looked up, want none", n)
	}
}

func TestSwitchingStreamingOffEmptiesQueuedStreamsAndThePlayingOnePlaysOn(t *testing.T) {
	h, _, base := newLinkHost(t)
	h.mustDo(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)
	h.mustDo(http.MethodPost, base+"/streams", `{"url":"https://x/mix","queue":true}`)

	if r := h.owner.setFeature("streaming", false); r.code != http.StatusOK {
		t.Fatalf("turn off: status = %d, body %s", r.code, r.msg)
	}
	got := h.streamed(base)
	if p := got.Status.Playing; p == nil || p.Title != "song" {
		t.Errorf("playing %+v, want the Stream to play on", p)
	}
	if q := got.Status.Queue; len(q) != 0 {
		t.Errorf("queue = %+v, want no Streams left", q)
	}
}

func TestALinkLookedUpWhileStreamingIsSwitchedOffIsNotQueued(t *testing.T) {
	h, l, base := newLinkHost(t)
	l.resolving = func(context.Context) error {
		if r := h.owner.setFeature("streaming", false); r.code != http.StatusOK {
			t.Errorf("turn off: status = %d, body %s", r.code, r.msg)
		}
		return nil
	}
	res := h.owner.do(http.MethodPost, base+"/streams", `{"url":"https://x/mix","queue":true}`)
	if res.Code != http.StatusConflict || decode(t, res)["error"] != streamingOff {
		t.Errorf("queue a link: status = %d, body %s, want 409 %q", res.Code, res.Body, streamingOff)
	}
	if q := h.streamed(base).Status.Queue; len(q) != 0 {
		t.Errorf("queue = %+v, want no Streams", q)
	}
}

func TestAHostStartingWithStreamingOffEmptiesQueuedStreams(t *testing.T) {
	h, _, base := newLinkHost(t)
	h.mustDo(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)
	h.mustDo(http.MethodPost, base+"/streams", `{"url":"https://x/mix","queue":true}`)

	// The Instances run, their Queues restored, when the API starts with
	// the switch forced off.
	o := h.o
	o.Features[feature.Streaming] = feature.ForcedOff
	h.h = server.New(o)
	h.owner.h = h.h
	if q := h.streamed(base).Status.Queue; len(q) != 0 {
		t.Errorf("queue = %+v, want no Streams left", q)
	}
}

const streamingForcedWithoutYtDlp = `"Streaming links is forced on by ACOUSTIC_BOT_STREAMING_ENABLED, but yt-dlp doesn't run." problem=streaming-forced-on`

func TestStreamingForcedOnWhileYtDlpDoesntRunIsAHostProblem(t *testing.T) {
	h, log := newLoggedHost(t, func(o *server.Options) {
		o.Features[feature.Streaming] = feature.ForcedOn
		o.YtDlp = brokenYtDlp{}
	})
	if got := log.warnings(); len(got) != 1 || got[0] != streamingForcedWithoutYtDlp {
		t.Errorf("at startup, warned %q, want once %q", got, streamingForcedWithoutYtDlp)
	}
	got := h.owner.problems()
	if len(got) != 1 || got[0].Kind != "streaming-forced-on" || got[0].Card != "ytdlp" {
		t.Errorf("problems = %+v, want streaming forced on, fixed on the yt-dlp card", got)
	}
}

func TestStreamingForcedOnWithYtDlpRunningIsNoProblem(t *testing.T) {
	h := newHostWith(t, func(o *server.Options) { o.Features[feature.Streaming] = feature.ForcedOn })
	if got := h.owner.problems(); len(got) != 0 {
		t.Errorf("problems = %+v, want none", got)
	}
}

// streamed reads the Instance at base as the Owner.
func (h *host) streamed(base string) streamedBody {
	h.t.Helper()
	res := h.owner.do(http.MethodGet, base, "")
	if res.Code != http.StatusOK {
		h.t.Fatalf("get: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[streamedBody](h.t, res)
}
