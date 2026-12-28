package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

const checkPath = "/api/v1/instances/check-account"

type accountBody struct {
	ServerAddress string            `json:"serverAddress"`
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Communities   []voice.Community `json:"communities"`
	InviteLink    string            `json:"inviteLink"`
}

func TestCheckingABotAccountShowsWhereAnInstanceCouldGo(t *testing.T) {
	h, fluxer := newFluxerHost(t)
	res := h.owner.do(http.MethodPost, checkPath, `{"platform":"fluxer","serverAddress":"FLUXER.example.org","token":"bot-token"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", res.Code, res.Body)
	}
	if strings.Contains(res.Body.String(), "bot-token") {
		t.Errorf("the answer holds the token: %s", res.Body)
	}
	want := accountBody{ServerAddress: fluxerAddress, ID: "9001", Name: "music", Communities: fluxer.Accounts["bot-token"].Communities}
	if got := decodeAs[accountBody](t, res); !reflect.DeepEqual(got, want) {
		t.Errorf("account = %+v, want %+v", got, want)
	}

	// An account in no community yet comes with a link to change that.
	res = h.owner.do(http.MethodPost, checkPath, `{"platform":"fluxer","serverAddress":"fluxer.example.org","token":"lonely-token"}`)
	if got := decodeAs[accountBody](t, res); got.InviteLink == "" || got.Communities == nil || len(got.Communities) != 0 {
		t.Errorf("lonely account = %+v, want an invite link", got)
	}
	if all, err := h.db.Instances(t.Context()); err != nil || len(all) != 0 {
		t.Errorf("Instances after the checks = %v, %v; want none", all, err)
	}
}

func TestCheckingABotAccountSaysWhatIsWrong(t *testing.T) {
	h, _ := newFluxerHost(t)
	for name, c := range map[string]struct{ body, says string }{
		"the token":           {`{"platform":"fluxer","serverAddress":"fluxer.example.org","token":"nope"}`, "token"},
		"the address":         {`{"platform":"fluxer","serverAddress":"other.example.org","token":"bot-token"}`, "address"},
		"no token":            {`{"platform":"fluxer","serverAddress":"fluxer.example.org"}`, "token"},
		"no address":          {`{"platform":"fluxer","token":"bot-token"}`, "address"},
		"a platform without":  {`{"platform":"teamspeak3","serverAddress":"ts.example.org","token":"x"}`, "bot accounts"},
		"an unknown platform": {`{"platform":"mumble","serverAddress":"x.example.org","token":"x"}`, "platform"},
	} {
		res := h.owner.do(http.MethodPost, checkPath, c.body)
		if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), c.says) {
			t.Errorf("%s: status = %d, body %s; want 400 about the %s", name, res.Code, res.Body, c.says)
		}
	}
}

func TestCheckingABotAccountNeedsThePermissionToCreateInstances(t *testing.T) {
	h, _ := newFluxerHost(t)
	pat, pu := h.addUser("pat")
	body := `{"platform":"fluxer","serverAddress":"fluxer.example.org","token":"bot-token"}`
	if res := pat.do(http.MethodPost, checkPath, body); res.Code != http.StatusForbidden {
		t.Errorf("without a Role: status = %d, want 403", res.Code)
	}
	h.grant(toUser(h.role("Admin"), pu))
	if res := pat.do(http.MethodPost, checkPath, body); res.Code != http.StatusOK {
		t.Errorf("as Admin: status = %d, body %s", res.Code, res.Body)
	}
}

func TestAFluxerInstanceIsCreatedWithItsBotAccount(t *testing.T) {
	h, fluxer := newFluxerHost(t)
	res := h.owner.do(http.MethodPost, "/api/v1/instances", stageJSON)
	if res.Code != http.StatusCreated {
		t.Fatalf("create: status = %d, body %s", res.Code, res.Body)
	}
	in := decodeInstance(t, res)
	if in.Platform != "fluxer" || in.ServerAddress != fluxerAddress || in.CommunityID != "500" || in.ChannelID != "20" || in.Identity != "9001" {
		t.Errorf("created = %+v", in)
	}
	path := fmt.Sprintf("/api/v1/instances/%d", in.ID)

	answers := map[string]*httptest.ResponseRecorder{"create": res}
	// Not connected yet, it can still be pointed at another channel.
	answers["channels"] = h.owner.do(http.MethodGet, path+"/channels", "")
	if got := decodeAs[[]voice.Channel](t, answers["channels"]); len(got) != 2 || got[1].ID != "21" {
		t.Errorf("channels while disconnected = %+v, want the community's", got)
	}
	answers["connect"] = h.owner.do(http.MethodPost, path+"/connect", "")
	h.waitFor(in.ID, "connected")
	if cfg := fluxer.Live()[0].Config(); cfg.Identity != "bot-token" || cfg.Address != fluxerAddress || cfg.Community != "500" || cfg.ChannelID != "20" {
		t.Errorf("connected with %+v", cfg)
	}
	answers["move"] = h.owner.do(http.MethodPost, path+"/move", `{"channelId":"21"}`)
	if got := decodeInstance(t, answers["move"]); got.Status.Channel == nil || got.Status.Channel.ID != "21" {
		t.Errorf("after the move = %+v", got.Status)
	}
	answers["edit"] = h.owner.do(http.MethodPatch, path, `{"name":"Main stage"}`)
	answers["list"] = h.owner.do(http.MethodGet, "/api/v1/instances", "")
	answers["disconnect"] = h.owner.do(http.MethodPost, path+"/disconnect", "")
	if len(fluxer.Live()) != 0 || !fluxer.Sessions()[0].Disconnected() {
		t.Error("it didn't leave the Voice server cleanly")
	}
	for name, res := range answers {
		if res.Code >= 300 || strings.Contains(res.Body.String(), "bot-token") {
			t.Errorf("%s: status = %d, or the token is in the answer: %s", name, res.Code, res.Body)
		}
	}
}

func TestAFluxerInstanceNeedsAnAccountThatFits(t *testing.T) {
	h, _ := newFluxerHost(t)
	for name, c := range map[string]struct{ from, to, says string }{
		"a wrong token":               {`"bot-token"`, `"nope"`, "token"},
		"no token":                    {`"token":"bot-token",`, ``, "token"},
		"a wrong address":             {`Fluxer.example.org`, `other.example.org`, "address"},
		"no address":                  {`Fluxer.example.org/`, ``, "address"},
		"a community it isn't in":     {`"500"`, `"999"`, "community"},
		"no community":                {`"communityId":"500",`, ``, "community"},
		"another community's channel": {`"20"`, `"30"`, "channel"},
		"no channel":                  {`,"channelId":"20"`, ``, "channel"},
		"a channel given by path":     {`"channelId":"20"`, `"channel":"Stage"`, "channel"},
		"a Voice server password":     {`"token"`, `"serverPassword":"x","token"`, "password"},
	} {
		body := strings.Replace(stageJSON, c.from, c.to, 1)
		if body == stageJSON {
			t.Fatalf("%s: nothing replaced", name)
		}
		res := h.owner.do(http.MethodPost, "/api/v1/instances", body)
		if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), c.says) {
			t.Errorf("%s: status = %d, body %s; want 400 about the %s", name, res.Code, res.Body, c.says)
		}
	}
	h.create(stageJSON)
	if res := h.owner.do(http.MethodPost, "/api/v1/instances", stageJSON); res.Code != http.StatusConflict {
		t.Errorf("a second Instance on the same account: status = %d, want 409", res.Code)
	}
}

// Sending the token to another address would hand it to whoever may edit the
// Instance.
func TestAFluxerInstanceStaysWithItsAccountAndInstallation(t *testing.T) {
	h, _ := newFluxerHost(t)
	in := h.create(stageJSON)
	path := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	for _, body := range []string{
		`{"serverAddress":"evil.example.org"}`, `{"communityId":"501"}`, `{"token":"lonely-token"}`, `{"channelId":""}`,
	} {
		if res := h.owner.do(http.MethodPatch, path, body); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", body, res.Code)
		}
	}
	if res := h.owner.do(http.MethodPatch, path, `{"serverAddress":"fluxer.example.org","communityId":"500","channelId":"21"}`); res.Code != http.StatusOK {
		t.Errorf("the same installation: status = %d, body %s", res.Code, res.Body)
	}
	if got := h.get(in.ID); got.ServerAddress != fluxerAddress || got.CommunityID != "500" || got.ChannelID != "21" {
		t.Errorf("after the edits = %+v", got)
	}
}
