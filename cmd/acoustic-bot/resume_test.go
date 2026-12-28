package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

func TestAConnectedFluxerInstanceComesBackAfterARestart(t *testing.T) {
	ctx := t.Context()
	fluxer := fluxerfake.New(t)
	fluxer.AddCommunity("1", "Friends", fluxerfake.VoiceChannel("10", "Lobby", "", 1), fluxerfake.VoiceChannel("11", "Music", "", 2))
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	create := func(name, community string) store.Instance {
		in, err := db.CreateInstance(ctx,
			store.InstanceSettings{Name: name, Nickname: name, ServerAddress: fluxer.Address, ChannelID: "11", CommandPrefix: "!"},
			store.InstanceIdentity{Platform: voice.Fluxer, Community: community, Secret: fluxerfake.Token, Public: fluxerfake.BotID}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	in, idle := create("Stage", "1"), create("Idle", "1")
	if err := db.SetInstanceConnected(ctx, in.ID, true); err != nil {
		t.Fatal(err)
	}

	for start := range 2 {
		m := instance.NewManager(instance.Options{Platforms: voice.Platforms{voice.Fluxer: fluxer.Platform()}})
		if err := resumeInstances(ctx, db, m); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(5 * time.Second); m.Status(in.ID).State != instance.Connected; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("start %d: status = %+v, want it connected", start, m.Status(in.ID))
			}
		}
		if got := fluxer.Occupied(); !slices.Equal(got, []string{"11"}) {
			t.Errorf("start %d: the bot is shown in %v, want 11", start, got)
		}
		if got := m.Status(idle.ID).State; got != instance.Disconnected {
			t.Errorf("start %d: the other Instance is %s", start, got)
		}
		stop, cancel := context.WithTimeout(ctx, 8*time.Second)
		m.Shutdown(stop)
		if errors.Is(stop.Err(), context.DeadlineExceeded) {
			t.Error("the Host didn't stop in time")
		}
		cancel()
		if got := fluxer.Occupied(); len(got) != 0 {
			t.Errorf("start %d: a ghost is left in %v", start, got)
		}
	}
}
