package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestAnAppTokensUseIsRecordedAtMostOnceAMinute(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, err := s.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := s.CreateAppGrant(ctx, store.AppGrant{User: alice.ID, Name: "Deck", Kind: store.AppPaired, Scopes: []access.Scope{access.ScopeSoundsPlay}, Instances: store.AllInstances()}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, use := range []struct {
		at, want time.Time
	}{
		{now.Add(time.Second), now.Add(time.Second)},
		{now.Add(30 * time.Second), now.Add(time.Second)},
		{now.Add(2 * time.Minute), now.Add(2 * time.Minute)},
	} {
		g, u, err := s.AppGrantByToken(ctx, token, use.at)
		if err != nil || u.ID != alice.ID {
			t.Fatalf("AppGrantByToken = %+v, %+v, %v", g, u, err)
		}
		gs, err := s.AppGrants(ctx, alice.ID)
		if err != nil || len(gs) != 1 {
			t.Fatalf("AppGrants = %+v, %v", gs, err)
		}
		if !gs[0].LastUsed.Equal(use.want) {
			t.Errorf("used at %v: last use %v, want %v", use.at, gs[0].LastUsed, use.want)
		}
	}
}

func TestAGrantLimitedToDeletedInstancesCoversNone(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, err := s.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	in, err := s.CreateInstance(ctx, lounge, store.InstanceIdentity{Secret: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := s.CreateAppGrant(ctx, store.AppGrant{User: alice.ID, Name: "Deck", Kind: store.AppPersonal, Scopes: []access.Scope{access.ScopeSoundsPlay}, Instances: store.OnlyInstances(in.ID)}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInstance(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	again, err := s.CreateInstance(ctx, lounge, store.InstanceIdentity{Secret: "y"}, now)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := s.AppGrantByToken(ctx, token, now)
	if err != nil {
		t.Fatal(err)
	}
	if g.Instances.All() || g.Covers(in.ID) || g.Covers(again.ID) {
		t.Errorf("grant = %+v covers Instances, want none once its only one is deleted", g)
	}
}

func TestDeletingAUserDeletesTheirAppGrants(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	if _, err := s.CreateFirstOwner(ctx, "alice", "h", now); err != nil {
		t.Fatal(err)
	}
	bob, err := s.CreateUser(ctx, "bob", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := s.CreateAppGrant(ctx, store.AppGrant{User: bob.ID, Name: "Deck", Kind: store.AppPersonal, Scopes: []access.Scope{access.ScopeSoundsRead}, Instances: store.AllInstances()}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AppGrantByToken(ctx, token, now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("token of a deleted User: err = %v, want ErrNotFound", err)
	}
	if gs, err := s.AppGrants(ctx, bob.ID); err != nil || len(gs) != 0 {
		t.Errorf("bob's grants = %+v, %v; want none", gs, err)
	}
}
