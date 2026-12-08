package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestAPairingTokenPairsOneEgressOnce(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, err := s.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	token, expires, err := s.CreateEgressPairing(ctx, alice.ID, "Home", now)
	if err != nil {
		t.Fatal(err)
	}
	if !expires.After(now) || token == "" {
		t.Fatalf("token %q expires %v, want after %v", token, expires, now)
	}

	e, cred, err := s.PairEgress(ctx, token, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if e.Owner != alice.ID || e.OwnerName != "alice" || e.Name != "Home" || cred == "" || cred == token {
		t.Errorf("paired %+v with credential %q", e, cred)
	}
	if _, _, err := s.PairEgress(ctx, token, now.Add(time.Minute)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("second pairing: err = %v, want ErrNotFound", err)
	}

	got, err := s.EgressByCredential(ctx, cred)
	if err != nil || got.ID != e.ID {
		t.Errorf("EgressByCredential = %+v, %v; want Egress %d", got, err, e.ID)
	}
	if _, err := s.EgressByCredential(ctx, token); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the pairing token as a credential: err = %v, want ErrNotFound", err)
	}
}

func TestAnExpiredPairingTokenPairsNothing(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, err := s.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	token, expires, err := s.CreateEgressPairing(ctx, alice.ID, "Home", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.PairEgress(ctx, token, expires); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if all, err := s.Egresses(ctx); err != nil || len(all) != 0 {
		t.Errorf("Egresses = %+v, %v; want none", all, err)
	}
}

func TestAnEgressKeepsItsTrafficAndLastSeen(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, err := s.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := s.CreateEgressPairing(ctx, alice.ID, "Home", now)
	if err != nil {
		t.Fatal(err)
	}
	e, _, err := s.PairEgress(ctx, token, now)
	if err != nil {
		t.Fatal(err)
	}
	if !e.LastSeen.IsZero() {
		t.Errorf("LastSeen = %v before it connected, want zero", e.LastSeen)
	}
	later := now.Add(time.Hour)
	if err := s.EgressSeen(ctx, e.ID, later); err != nil {
		t.Fatal(err)
	}
	if err := s.AddEgressTraffic(ctx, e.ID, 100, 5000, later); err != nil {
		t.Fatal(err)
	}
	if err := s.AddEgressTraffic(ctx, e.ID, 20, 300, later.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Egress(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.BytesUp != 120 || got.BytesDown != 5300 || !got.LastSeen.Equal(later.Add(time.Minute)) {
		t.Errorf("Egress = %+v, want 120 up, 5300 down, last seen %v", got, later.Add(time.Minute))
	}

	if err := s.DeleteEgress(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Egress(ctx, e.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("after delete: err = %v, want ErrNotFound", err)
	}
	if err := s.DeleteEgress(ctx, e.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("delete twice: err = %v, want ErrNotFound", err)
	}
}
