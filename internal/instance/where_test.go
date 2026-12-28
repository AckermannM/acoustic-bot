package instance_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// onTeamSpeak are the Voice identities with those UIDs on TeamSpeak 3.
func onTeamSpeak(uids ...string) []voice.IdentityKey {
	var out []voice.IdentityKey
	for _, uid := range uids {
		out = append(out, voice.TeamSpeak3.IdentityKey("", uid))
	}
	return out
}

func TestWhereFindsTheConnectedInstancesInTheChannelsOfThoseUIDs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		inLounge := cfg
		inLounge.Channel = "Music/Lounge"
		m.Connect(9, cfg)
		m.Connect(7, cfg)
		m.Connect(8, inLounge)
		m.Connect(6, cfg)
		time.Sleep(time.Minute) // attempts to one Voice server take turns
		synctest.Wait()
		if err := m.Disconnect(t.Context(), 6); err != nil {
			t.Fatal(err)
		}
		p.Join(bob) // in Music
		p.Join(voice.Client{ID: "12", UID: "uid-carol", Nickname: "Carol", ChannelID: "1"})
		synctest.Wait()

		for _, c := range []struct {
			uids []string // on TeamSpeak
			want []int64
		}{
			{[]string{"uid-bob"}, []int64{7, 9}},
			{[]string{"uid-nobody", "uid-bob"}, []int64{7, 9}},
			{[]string{"uid-carol"}, nil},
			{nil, nil},
		} {
			if got := m.Where(onTeamSpeak(c.uids...)); !slices.Equal(got, c.want) {
				t.Errorf("Where(%q) = %v, want %v", c.uids, got, c.want)
			}
		}

		p.MoveClient("11", "3")
		if got := m.Where(onTeamSpeak("uid-bob")); !slices.Equal(got, []int64{8}) {
			t.Errorf("Where(uid-bob) after Bob moved to the Lounge = %v, want [8]", got)
		}
	})
}

func TestWhereTellsEqualUIDsOnPlatformsAndInstallationsApart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := []voice.Channel{{ID: "20", Name: "Stage", Path: "Stage"}}
		ts := &voicetest.Platform{Channels: channels}
		org, com := &voicetest.Platform{Channels: stage}, &voicetest.Platform{Channels: stage}
		m := instance.NewManager(instance.Options{
			Platforms: voice.Platforms{
				voice.TeamSpeak3: ts,
				voice.Fluxer:     voicetest.Installations{"https://fluxer.example.org": org, "https://fluxer.example.com": com},
			},
			Backoff: backoff,
		})
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		at := func(address, community string) voice.Config {
			return voice.Config{Platform: voice.Fluxer, Identity: "token", Address: address, Community: community, Nickname: "DJ Bot", ChannelID: "20"}
		}
		m.Connect(1, cfg)
		// Two communities of one installation, its address written differently.
		m.Connect(2, at("https://fluxer.example.org", "500"))
		m.Connect(3, at("Fluxer.example.org:443/", "501"))
		m.Connect(4, at("https://fluxer.example.com", "500"))
		synctest.Wait()

		// Somebody has the same UID everywhere.
		ts.Join(voice.Client{ID: "7", UID: "501", ChannelID: ts.Live()[0].Channel().ID})
		org.Join(voice.Client{ID: "501", UID: "501", ChannelID: "20"})
		com.Join(voice.Client{ID: "501", UID: "501", ChannelID: "20"})
		// And someone the Voice server doesn't name.
		com.Join(voice.Client{ID: "502", ChannelID: "20"})
		synctest.Wait()

		for _, c := range []struct {
			who  []voice.IdentityKey
			want []int64
		}{
			{onTeamSpeak("501"), []int64{1}},
			{[]voice.IdentityKey{voice.Fluxer.IdentityKey("fluxer.example.org", "501")}, []int64{2, 3}},
			{[]voice.IdentityKey{voice.Fluxer.IdentityKey("fluxer.example.com", "501")}, []int64{4}},
			{[]voice.IdentityKey{voice.Fluxer.IdentityKey("fluxer.example.net", "501")}, nil},
			{append(onTeamSpeak("501"), voice.Fluxer.IdentityKey("fluxer.example.com", "501")), []int64{1, 4}},
			{[]voice.IdentityKey{{}, voice.Fluxer.IdentityKey("fluxer.example.com", "")}, nil},
		} {
			if got := m.Where(c.who); !slices.Equal(got, c.want) {
				t.Errorf("Where(%+v) = %v, want %v", c.who, got, c.want)
			}
		}
	})
}
