package store_test

import (
	"errors"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

var lounge = store.InstanceSettings{
	Name:                    "Lounge",
	Nickname:                "Lounge Bot",
	ServerAddress:           "ts.example.org:9987",
	ServerPassword:          "server-secret",
	Channel:                 "Music/Lounge",
	ChannelPassword:         "channel-secret",
	CommandPrefix:           ".",
	NowPlayingInChat:        true,
	NowPlayingInDescription: true,
	TalkDuckVolume:          40,
	SoundDuckVolume:         20,
	AloneMode:               store.AloneStop,
	FollowUID:               "uid-bob",
	RememberChannel:         true,
	ReturnAfterKick:         true,
}

func TestAnInstanceKeepsItsVoicePlatform(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	for given, want := range map[voice.PlatformID]voice.PlatformID{"": voice.TeamSpeak3, voice.Fluxer: voice.Fluxer} {
		created, err := s.CreateInstance(ctx, lounge, store.InstanceIdentity{Platform: given, Secret: "x"}, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.UpdateInstance(ctx, created.ID, lounge, nil); err != nil {
			t.Fatal(err)
		}
		got, err := s.Instance(ctx, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if created.Identity.Platform != want || got.Identity.Platform != want {
			t.Errorf("created on %q: %q, then %q; want %q", given, created.Identity.Platform, got.Identity.Platform, want)
		}
	}
}

func TestAFluxerInstanceKeepsItsCommunityAndToken(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	id := store.InstanceIdentity{Platform: voice.Fluxer, Community: "15868", Secret: "bot-token", Public: "9001"}
	created, err := s.CreateInstance(ctx, lounge, id, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateInstance(ctx, created.ID, lounge, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.Instance(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if created.Identity != id || got.Identity != id {
		t.Errorf("identity = %+v, then %+v; want %+v", created.Identity, got.Identity, id)
	}
}

func TestAMovedInstanceRemembersItsChannelByID(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	in, err := s.CreateInstance(ctx, lounge, store.InstanceIdentity{Secret: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SetInstanceChannel(ctx, in.ID, "42", ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.Instance(ctx, in.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := lounge
	want.Channel, want.ChannelID, want.ChannelPassword = "", "42", ""
	if got.Settings != want {
		t.Errorf("settings = %+v, want %+v", got.Settings, want)
	}
	if err := s.SetInstanceChannel(ctx, in.ID+1, "42", ""); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a missing Instance: err = %v, want ErrNotFound", err)
	}
}

func TestAnInstanceKeepsItsSettingsAndIdentity(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)

	created, err := s.CreateInstance(ctx, lounge, store.InstanceIdentity{Secret: "identity-secret", Public: "uid-1"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.Settings != lounge || created.Connected {
		t.Errorf("created = %+v", created)
	}

	got, err := s.Instance(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Settings != lounge || got.Identity.Secret != "identity-secret" || got.Identity.Public != "uid-1" || !got.CreatedAt.Equal(now) {
		t.Errorf("Instance = %+v, want the settings and identity it was created with", got)
	}
}

func TestInstancesAreListedInCreationOrder(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)

	for _, name := range []string{"Lounge", "Gaming", "AFK"} {
		set := lounge
		set.Name = name
		if _, err := s.CreateInstance(ctx, set, store.InstanceIdentity{Secret: "s-" + name}, now); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.Instances(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, in := range all {
		names = append(names, in.Settings.Name)
	}
	if len(names) != 3 || names[0] != "Lounge" || names[1] != "Gaming" || names[2] != "AFK" {
		t.Errorf("names = %v", names)
	}
}

func TestUpdatingAnInstanceKeepsItsIdentity(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	in, err := s.CreateInstance(ctx, lounge, store.InstanceIdentity{Secret: "identity-secret", Public: "uid-1"}, now)
	if err != nil {
		t.Fatal(err)
	}

	changed := lounge
	changed.Nickname, changed.ChannelPassword = "Renamed", ""
	changed.Channel, changed.ChannelID = "", "42"
	if err := s.UpdateInstance(ctx, in.ID, changed, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.Instance(ctx, in.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Settings != changed || got.Identity.Secret != "identity-secret" {
		t.Errorf("Instance = %+v, want %+v with the same identity", got, changed)
	}
	if err := s.UpdateInstance(ctx, in.ID, changed, new("new-secret")); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Instance(ctx, in.ID); err != nil || got.Identity.Secret != "new-secret" || got.Identity.Public != "uid-1" || got.Settings != changed {
		t.Errorf("Instance with a new secret = %+v, %v; want only that changed", got, err)
	}
	if err := s.UpdateInstance(ctx, in.ID+1, changed, nil); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("updating a missing Instance: err = %v, want ErrNotFound", err)
	}
}

func TestAnInstanceRemembersWhetherItShouldBeConnected(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	in, err := s.CreateInstance(ctx, lounge, store.InstanceIdentity{Secret: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SetInstanceConnected(ctx, in.ID, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Instance(ctx, in.ID); !got.Connected {
		t.Errorf("Connected = false after SetInstanceConnected(true)")
	}
	if err := s.SetInstanceConnected(ctx, in.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Instance(ctx, in.ID); got.Connected {
		t.Errorf("Connected = true after SetInstanceConnected(false)")
	}
}

func TestADeletedInstanceIsGone(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	in, err := s.CreateInstance(ctx, lounge, store.InstanceIdentity{Secret: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteInstance(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Instance(ctx, in.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Instance after delete: err = %v, want ErrNotFound", err)
	}
	if err := s.DeleteInstance(ctx, in.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleting twice: err = %v, want ErrNotFound", err)
	}
}
