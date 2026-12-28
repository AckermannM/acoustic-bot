package server_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// fluxerAt adds a connected Instance on the Fluxer installation at address.
func (h *soundHost) fluxerAt(name, address string) instanceBody {
	h.t.Helper()
	in, err := h.db.CreateInstance(h.t.Context(), store.InstanceSettings{
		Name: name, Nickname: name + " Bot", ServerAddress: address, ChannelID: "20", CommandPrefix: "!",
	}, store.InstanceIdentity{Platform: voice.Fluxer, Secret: "token " + name, Public: "9001", Community: "500"}, time.Now())
	if err != nil {
		h.t.Fatal(err)
	}
	h.mustDo(http.MethodPost, fmt.Sprintf("/api/v1/instances/%d/connect", in.ID), "")
	return h.waitFor(in.ID, "connected")
}

// A Sound plays, and "where I am" is, only where the User's own account is:
// not where somebody has the same UID on another platform or installation.
func TestSoundsPlayWhereTheUsersOwnAccountIs(t *testing.T) {
	sh := newSoundHost(t)
	org, com := newFluxer(), newFluxer()
	sh.host = sh.restartedWith(voice.Platforms{
		voice.TeamSpeak3: sh.platform,
		voice.Fluxer:     voicetest.Installations{"https://fluxer.example.org": org, "https://fluxer.example.com": com},
	})
	music := sh.connected(inMusicJSON)
	orgStage := sh.fluxerAt("Org", "https://fluxer.example.org")
	comStage := sh.fluxerAt("Com", "https://fluxer.example.com")
	all := []instanceBody{music, orgStage, comStage}
	// Somebody has the UID 501 in the channel of each.
	sh.platform.Join(voice.Client{ID: "7", UID: "501", ChannelID: "2"})
	org.Join(voice.Client{ID: "501", UID: "501", ChannelID: "20"})
	com.Join(voice.Client{ID: "501", UID: "501", ChannelID: "20"})

	pat, pu := sh.addUser("pat")
	sh.grant(toUser(sh.role("Listener"), pu))
	links := fmt.Sprintf("/api/v1/users/%d/voice-identities", pu.ID)
	for _, c := range []struct {
		identity string
		at       instanceBody
	}{
		{`{"platform":"fluxer","installation":"fluxer.example.com","uid":"501"}`, comStage},
		{`{"platform":"fluxer","installation":"fluxer.example.org","uid":"501"}`, orgStage},
		{`{"uid":"501"}`, music},
	} {
		res := sh.owner.do(http.MethodPost, links, c.identity)
		if res.Code != http.StatusCreated {
			t.Fatalf("link %s: status = %d, body %s", c.identity, res.Code, res.Body)
		}
		linked := decodeAs[voiceIdentityBody](t, res)

		where := pat.do(http.MethodGet, "/api/v1/instances/where-i-am", "")
		if where.Code != http.StatusOK {
			t.Fatalf("%s: where I am: status = %d, body %s", c.identity, where.Code, where.Body)
		}
		if got := decodeInstance(t, where); got.ID != c.at.ID {
			t.Errorf("%s: I am at Instance %d, want %d", c.identity, got.ID, c.at.ID)
		}
		for _, in := range all {
			got := youAreHere(t, pat.do(http.MethodGet, fmt.Sprintf("/api/v1/instances/%d", in.ID), ""))
			if want := in.ID == c.at.ID; got != want {
				t.Errorf("%s: youAreHere at %s = %t, want %t", c.identity, in.Name, got, want)
			}
			if in.ID != c.at.ID {
				sh.mustRefuseOutside(playOn(pat, sh.rimshot, in.ID), in.ID)
			}
		}
		sh.mustPlayOn(playWhereIAm(pat, sh.rimshot), c.at.ID, "Rimshot")
		sh.mustDo(http.MethodPost, "/api/v1/sounds/stop", fmt.Sprintf(`{"instance":%d}`, c.at.ID))
		sh.mustDo(http.MethodDelete, fmt.Sprintf("%s/%d", links, linked.ID), "")
		sh.clock.add(time.Minute)
	}
}

// Follow me is after one account: not after somebody who has the same UID on
// another platform or installation.
func TestAnInstanceFollowsOnlyTheAccountOnItsOwnVoiceServer(t *testing.T) {
	sh := newSoundHost(t)
	org, com := newFluxer(), newFluxer()
	sh.host = sh.restartedWith(voice.Platforms{
		voice.TeamSpeak3: sh.platform,
		voice.Fluxer:     voicetest.Installations{"https://fluxer.example.org": org, "https://fluxer.example.com": com},
	})
	sh.connected(inMusicJSON)
	stage := sh.fluxerAt("Org", "https://fluxer.example.org")
	sh.fluxerAt("Com", "https://fluxer.example.com")
	sh.mustDo(http.MethodPatch, fmt.Sprintf("/api/v1/instances/%d", stage.ID), `{"followUid":"501"}`)
	for _, p := range []*voicetest.Platform{sh.platform, org, com} {
		p.Join(voice.Client{ID: "501", UID: "501", ChannelID: "20"})
	}

	sh.platform.MoveClient("501", "3")
	com.MoveClient("501", "21")
	time.Sleep(50 * time.Millisecond)
	if moves := org.Live()[0].Moves(); len(moves) != 0 {
		t.Errorf("moves = %v after the same UID moved elsewhere, want none", moves)
	}
	org.MoveClient("501", "21")
	for deadline := time.Now().Add(5 * time.Second); org.Live()[0].Channel().ID != "21"; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the Instance didn't follow the account")
		}
	}
	if n := len(com.Live()[0].Moves()) + len(sh.platform.Live()[0].Moves()); n != 0 {
		t.Errorf("%d moves of the other Instances, want none", n)
	}
}
