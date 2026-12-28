package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

func TestAChannelAnInstanceCantJoinSaysWhy(t *testing.T) {
	h, fluxer := newFluxerHost(t)
	const reason = "bots can't take part in peer-to-peer calls"
	fluxer.Channels[1].Unavailable = reason
	in := h.create(stageJSON)
	if res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/connect", in.ID), ""); res.Code != http.StatusAccepted {
		t.Fatalf("connect: status = %d, body %s", res.Code, res.Body)
	}
	h.waitFor(in.ID, "connected")

	res := h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/instances/%d/channels", in.ID), "")
	var chs []voice.Channel
	if err := json.Unmarshal(res.Body.Bytes(), &chs); err != nil {
		t.Fatal(err)
	}
	if len(chs) != 2 || chs[0].Unavailable != "" || chs[1].Unavailable != reason {
		t.Errorf("channels = %+v, want the second alone unavailable", chs)
	}
	res = h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/move", in.ID), `{"channelId":"21"}`)
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "peer-to-peer") {
		t.Errorf("move there: status = %d, body %s; want 409 with the reason", res.Code, res.Body)
	}
	if n := len(fluxer.Live()[0].Moves()); n != 0 {
		t.Errorf("the Instance tried %d moves", n)
	}
}
