package server_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAFluxerInstanceGoesOnWithANewTokenOfItsBotAccount(t *testing.T) {
	h, fluxer := newFluxerHost(t)
	reset := fluxer.Accounts["bot-token"]
	reset.Identity.Secret = "reset-token"
	fluxer.Accounts["reset-token"] = reset
	in := h.create(stageJSON)
	path := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.owner.do(http.MethodPost, path+"/connect", "")
	before := h.waitFor(in.ID, "connected")

	answers := map[string]*httptest.ResponseRecorder{}
	answers["replace"] = h.owner.do(http.MethodPatch, path, `{"token":"reset-token"}`)
	if got := h.get(in.ID); !reflect.DeepEqual(got, before) {
		t.Errorf("after the new token = %+v, want everything as before: %+v", got, before)
	}
	if live := fluxer.Live(); len(live) != 1 || live[0].Config().Identity != "bot-token" {
		t.Errorf("live sessions = %d, want the one there was", len(live))
	}
	// A later edit without a token keeps the new one.
	answers["edit"] = h.owner.do(http.MethodPatch, path, `{"name":"Main stage"}`)
	answers["disconnect"] = h.owner.do(http.MethodPost, path+"/disconnect", "")
	answers["connect"] = h.owner.do(http.MethodPost, path+"/connect", "")
	h.waitFor(in.ID, "connected")
	if live := fluxer.Live(); len(live) != 1 || live[0].Config().Identity != "reset-token" || live[0].Config().ChannelID != "20" {
		t.Errorf("the next connect didn't use the new token in the same channel")
	}
	for name, res := range answers {
		if res.Code >= 300 || strings.Contains(res.Body.String(), "-token") {
			t.Errorf("%s: status = %d, or a token is in the answer: %s", name, res.Code, res.Body)
		}
	}
}

func TestAReconnectUsesTheNewToken(t *testing.T) {
	h, fluxer := newFluxerHost(t)
	reset := fluxer.Accounts["bot-token"]
	reset.Identity.Secret = "reset-token"
	fluxer.Accounts["reset-token"] = reset
	in := h.create(stageJSON)
	path := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.owner.do(http.MethodPost, path+"/connect", "")
	h.waitFor(in.ID, "connected")
	h.owner.do(http.MethodPatch, path, `{"token":"reset-token"}`)

	fluxer.Live()[0].Drop(errors.New("the token was reset"))
	for deadline := time.Now().Add(5 * time.Second); len(fluxer.Sessions()) < 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it didn't reconnect")
		}
	}
	if got := fluxer.Sessions()[1].Config().Identity; got != "reset-token" {
		t.Error("the reconnect used the old token")
	}
}

func TestATokenThatDoesntFitTheInstanceIsRefused(t *testing.T) {
	h, _ := newFluxerHost(t)
	in := h.create(stageJSON)
	path := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	for name, c := range map[string]struct{ body, says string }{
		"another bot account's":        {`{"name":"Other","token":"lonely-token"}`, "create a new Instance"},
		"one Fluxer doesn't know":      {`{"name":"Other","token":"nope"}`, "doesn't accept this bot token"},
		"an empty one":                 {`{"name":"Other","token":""}`, "Give the bot token"},
		"one for another installation": {`{"name":"Other","token":"bot-token","serverAddress":"other.example.org"}`, "installation can't be changed"},
	} {
		res := h.owner.do(http.MethodPatch, path, c.body)
		if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), c.says) || strings.Contains(res.Body.String(), "-token") {
			t.Errorf("%s: status = %d, body %s; want 400 saying %q", name, res.Code, res.Body, c.says)
		}
	}
	stored, err := h.db.Instance(t.Context(), in.ID)
	if err != nil || stored.Identity.Secret != "bot-token" || stored.Settings.Name != "Stage" {
		t.Errorf("after the refusals: name %q, err %v; want the Instance as it was", stored.Settings.Name, err)
	}
}
