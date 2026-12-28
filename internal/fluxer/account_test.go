package fluxer_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

func TestCheckingAnAccountListsItsCommunitiesAndVoiceChannels(t *testing.T) {
	s := newServer(t)
	s.AddCommunity("2", "Work", fluxerfake.VoiceChannel("40", "Meeting", "", 1))
	got, err := s.Platform().CheckAccount(t.Context(), strings.ToUpper(s.Address)+"/", " Bot "+fluxerfake.Token+"\n")
	if err != nil {
		t.Fatal(err)
	}
	want := voice.Account{
		Address:  s.Address,
		Identity: voice.Identity{Secret: fluxerfake.Token, Public: fluxerfake.BotID},
		Name:     "music",
		Communities: []voice.Community{
			{ID: "1", Name: "Friends", Channels: []voice.Channel{
				{ID: "10", Name: "Lobby", Path: "Lobby", Bitrate: 64_000},
				{ID: "11", Name: "Loud", Path: "Music/Loud", Bitrate: 64_000},
				{ID: "12", Name: "Quiet", Path: "Music/Quiet", Bitrate: 64_000},
			}},
			{ID: "2", Name: "Work", Channels: []voice.Channel{{ID: "40", Name: "Meeting", Path: "Meeting", Bitrate: 64_000}}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("account = %+v, want %+v", got, want)
	}
}

func TestAnAccountInNoCommunityHasAnInviteLink(t *testing.T) {
	s := fluxerfake.New(t)
	got, err := s.Platform().CheckAccount(t.Context(), s.Address, fluxerfake.Token)
	if err != nil {
		t.Fatal(err)
	}
	link, err := url.Parse(got.InviteLink)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Communities) != 0 || !strings.HasSuffix(link.Path, "/oauth2/authorize") ||
		link.Query().Get("client_id") != "77" || link.Query().Get("scope") != "bot" {
		t.Errorf("account = %+v, want an invite link for application 77", got)
	}
	if strings.Contains(got.InviteLink, "secret") {
		t.Error("the invite link holds the token")
	}
}

func TestCheckingAnAccountSaysWhatIsWrong(t *testing.T) {
	s := newServer(t)
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	for _, c := range []struct {
		name, address, token string
		want                 error
	}{
		{"a wrong token", s.Address, "1000.wrong", voice.ErrBadToken},
		{"another web server", other.URL, fluxerfake.Token, voice.ErrNoInstallation},
		{"nothing there", "http://127.0.0.1:1", fluxerfake.Token, voice.ErrNoInstallation},
		{"no address", "not an address", fluxerfake.Token, voice.ErrNoInstallation},
	} {
		if _, err := s.Platform().CheckAccount(t.Context(), c.address, c.token); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
}
