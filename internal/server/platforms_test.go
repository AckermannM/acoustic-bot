package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// newFluxer is a fake Fluxer community: its bot accounts are made there, not
// on the Host.
func newFluxer() *voicetest.Platform {
	return &voicetest.Platform{
		Channels:      []voice.Channel{{ID: "20", Name: "Stage", Path: "Stage"}, {ID: "21", Name: "Quiet", Path: "Quiet"}},
		NoNewIdentity: true,
		Accounts: map[string]voice.Account{
			"bot-token": {
				Address: fluxerAddress, Identity: voice.Identity{Secret: "bot-token", Public: "9001"}, Name: "music",
				Communities: []voice.Community{
					{ID: "500", Name: "Friends", Channels: []voice.Channel{{ID: "20", Name: "Stage", Path: "Stage"}, {ID: "21", Name: "Quiet", Path: "Quiet"}}},
					{ID: "501", Name: "Work", Channels: []voice.Channel{{ID: "30", Name: "Meeting", Path: "Meeting"}}},
				},
			},
			"lonely-token": {
				Address: fluxerAddress, Identity: voice.Identity{Secret: "lonely-token", Public: "9002"}, Name: "lonely",
				InviteLink: fluxerAddress + "/oauth2/authorize?client_id=9002",
			},
		},
	}
}

// fluxerAddress is where the fake Fluxer installation is.
const fluxerAddress = "https://fluxer.example.org"

// stageJSON creates an Instance on newFluxer.
const stageJSON = `{"platform":"fluxer","name":"Stage","nickname":"Stage Bot","serverAddress":"Fluxer.example.org/",
	"token":"bot-token","communityId":"500","channelId":"20"}`

// newFluxerHost is a Host with TeamSpeak and newFluxer.
func newFluxerHost(t *testing.T) (*host, *voicetest.Platform) {
	t.Helper()
	h := newHost(t)
	fluxer := newFluxer()
	return h.restartedWith(voice.Platforms{voice.TeamSpeak3: h.platform, voice.Fluxer: fluxer}), fluxer
}

// addFluxerInstance adds an Instance on Fluxer to the Host.
func (h *host) addFluxerInstance() instanceBody {
	h.t.Helper()
	in, err := h.db.CreateInstance(h.t.Context(), store.InstanceSettings{
		Name: "Stage", Nickname: "Stage Bot", ServerAddress: "ts.example.org", ChannelID: "20", CommandPrefix: "!",
	}, store.InstanceIdentity{Platform: voice.Fluxer, Secret: "bot-token", Public: "9001"}, time.Now())
	if err != nil {
		h.t.Fatal(err)
	}
	return h.get(in.ID)
}

func TestAnInstanceIsOnTeamSpeakUnlessItNamesAVoicePlatform(t *testing.T) {
	h := newHost(t)
	if in := h.create(loungeJSON); in.Platform != "teamspeak3" {
		t.Errorf("platform of an Instance created without one = %q, want teamspeak3", in.Platform)
	}
	in := h.create(strings.Replace(loungeJSON, "{", `{"platform":"teamspeak3",`, 1))
	if got := h.get(in.ID); got.Platform != "teamspeak3" {
		t.Errorf("platform = %q, want teamspeak3", got.Platform)
	}
	// This Host has no Fluxer adapter.
	for _, platform := range []string{"fluxer", "mumble", ""} {
		body := fmt.Sprintf(`{"platform":%q,"name":"Stage","nickname":"Stage Bot","serverAddress":"x.example.org"}`, platform)
		if res := h.owner.do(http.MethodPost, "/api/v1/instances", body); res.Code != http.StatusBadRequest {
			t.Errorf("create on %q: status = %d, want 400", platform, res.Code)
		}
	}
}

func TestOneHostRunsInstancesOfTwoVoicePlatforms(t *testing.T) {
	h := newHost(t)
	fluxer := newFluxer()
	h = h.restartedWith(voice.Platforms{voice.TeamSpeak3: h.platform, voice.Fluxer: fluxer})
	lounge, stage := h.create(loungeJSON), h.addFluxerInstance()
	if stage.Platform != "fluxer" {
		t.Errorf("platform = %q, want fluxer", stage.Platform)
	}

	for _, in := range []instanceBody{lounge, stage} {
		if res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/connect", in.ID), ""); res.Code != http.StatusAccepted {
			t.Fatalf("connect: status = %d, body %s", res.Code, res.Body)
		}
	}
	if got := h.waitFor(lounge.ID, "connected"); got.Status.Channel == nil || got.Status.Channel.Path != "Music" {
		t.Errorf("on TeamSpeak = %+v, want it in Music", got.Status)
	}
	if got := h.waitFor(stage.ID, "connected"); got.Status.Channel == nil || got.Status.Channel.Path != "Stage" {
		t.Errorf("on Fluxer = %+v, want it in Stage", got.Status)
	}
	if len(h.platform.Live()) != 1 || len(fluxer.Live()) != 1 || fluxer.Live()[0].Config().Identity != "bot-token" {
		t.Errorf("sessions: %d on TeamSpeak, %d on Fluxer; want one each", len(h.platform.Live()), len(fluxer.Live()))
	}
}

func TestTheVoicePlatformOfAnInstanceCantBeChanged(t *testing.T) {
	h := newHost(t)
	h = h.restartedWith(voice.Platforms{voice.TeamSpeak3: h.platform, voice.Fluxer: newFluxer()})
	in := h.create(loungeJSON)
	target := fmt.Sprintf("/api/v1/instances/%d", in.ID)

	if res := h.owner.do(http.MethodPatch, target, `{"platform":"fluxer","name":"Moved"}`); res.Code != http.StatusBadRequest {
		t.Errorf("change the platform: status = %d, want 400", res.Code)
	}
	if got := h.get(in.ID); got.Platform != "teamspeak3" || got.Name != "Lounge" {
		t.Errorf("after the refusal = %+v, want it unchanged", got)
	}
	// Sending it back as it is, as a form may, is fine.
	if res := h.owner.do(http.MethodPatch, target, `{"platform":"teamspeak3","name":"Bar"}`); res.Code != http.StatusOK {
		t.Errorf("edit with the same platform: status = %d, body %s", res.Code, res.Body)
	}
}

func TestWhatOnlyTeamSpeakHasIsRefusedOnFluxer(t *testing.T) {
	h := newHost(t)
	h = h.restartedWith(voice.Platforms{voice.TeamSpeak3: h.platform, voice.Fluxer: newFluxer()})
	stage := h.addFluxerInstance()
	target := fmt.Sprintf("/api/v1/instances/%d", stage.ID)
	for name, c := range map[string]struct{ method, target, body string }{
		"a generated identity":      {http.MethodPost, "/api/v1/instances", `{"platform":"fluxer","name":"Two","nickname":"Second","serverAddress":"x.example.org"}`},
		"a Voice server's password": {http.MethodPatch, target, `{"serverPassword":"x"}`},
		"a channel password":        {http.MethodPatch, target, `{"channelPassword":"x"}`},
		"a move with a password":    {http.MethodPost, target + "/move", `{"channelId":"21","channelPassword":"x"}`},
		"a TeamSpeak UID to follow": {http.MethodPatch, target, `{"followUid":"ZGVtb3VpZGZvcnRlc3Rz="}`},
		"a bot token for TeamSpeak": {http.MethodPost, "/api/v1/instances", strings.Replace(loungeJSON, "{", `{"token":"x",`, 1)},
		"a server-group Grant": {http.MethodPost, "/api/v1/grants", mustJSON(map[string]any{
			"roleId": h.role("Curator").ID, "instanceId": stage.ID,
			"subject": map[string]any{"kind": "serverGroup", "serverGroup": 7, "voiceServer": "ts.example.org"},
		})},
	} {
		if res := h.owner.do(c.method, c.target, c.body); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400, body %s", name, res.Code, res.Body)
		}
	}
	if res := h.owner.do(http.MethodPatch, target, `{"name":"Main stage"}`); res.Code != http.StatusOK {
		t.Errorf("rename: status = %d, body %s", res.Code, res.Body)
	}
}
