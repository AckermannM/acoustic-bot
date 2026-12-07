package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestALinkCodeLinksTheVoiceIdentityThatSendsIt(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, err := s.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}

	code, expires, err := s.CreateLinkCode(ctx, alice.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if !expires.After(now) {
		t.Errorf("expires = %v, want after %v", expires, now)
	}
	// Typed by hand in chat: case and the dash don't matter.
	typed := strings.ToLower(strings.ReplaceAll(code, "-", ""))
	u, err := s.RedeemLinkCode(ctx, typed, "uid-alice=", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != alice.ID {
		t.Errorf("redeemed for User %d, want %d", u.ID, alice.ID)
	}
	got, err := s.UserByVoiceIdentity(ctx, "uid-alice=")
	if err != nil || got.ID != alice.ID {
		t.Errorf("UserByVoiceIdentity = %+v, %v; want alice", got, err)
	}
	ids, err := s.UserVoiceIdentities(ctx, alice.ID)
	if err != nil || len(ids) != 1 || ids[0].UID != "uid-alice=" {
		t.Errorf("UserVoiceIdentities = %+v, %v; want uid-alice=", ids, err)
	}

	// A code works once.
	if _, err := s.RedeemLinkCode(ctx, code, "uid-other=", now.Add(time.Minute)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("second redeem: err = %v, want ErrNotFound", err)
	}
}

func TestALinkCodeExpiresAndIsReplacedByANewOne(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)

	old, expires, err := s.CreateLinkCode(ctx, alice.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemLinkCode(ctx, old, "uid-a=", expires); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("redeem at expiry: err = %v, want ErrNotFound", err)
	}

	first, _, _ := s.CreateLinkCode(ctx, alice.ID, now)
	second, _, _ := s.CreateLinkCode(ctx, alice.ID, now)
	if _, err := s.RedeemLinkCode(ctx, first, "uid-a=", now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("redeem a replaced code: err = %v, want ErrNotFound", err)
	}
	if _, err := s.RedeemLinkCode(ctx, second, "uid-a=", now); err != nil {
		t.Errorf("redeem the newest code: %v", err)
	}
	if _, err := s.RedeemLinkCode(ctx, "", "uid-a=", now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("redeem an empty code: err = %v, want ErrNotFound", err)
	}
}

func TestRedeemingMovesAVoiceIdentityToTheCodesUser(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	bob, _ := s.CreateUser(ctx, "bob", "h", now)
	if _, err := s.LinkVoiceIdentity(ctx, alice.ID, "uid-shared=", now); err != nil {
		t.Fatal(err)
	}

	code, _, _ := s.CreateLinkCode(ctx, bob.ID, now)
	if _, err := s.RedeemLinkCode(ctx, code, "uid-shared=", now); err != nil {
		t.Fatal(err)
	}

	if u, err := s.UserByVoiceIdentity(ctx, "uid-shared="); err != nil || u.ID != bob.ID {
		t.Errorf("UserByVoiceIdentity = %+v, %v; want bob", u, err)
	}
	if ids, _ := s.UserVoiceIdentities(ctx, alice.ID); len(ids) != 0 {
		t.Errorf("alice's Voice identities = %+v, want none", ids)
	}
}

func TestLinkingByHandRefusesAnotherUsersVoiceIdentity(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	bob, _ := s.CreateUser(ctx, "bob", "h", now)
	vi, err := s.LinkVoiceIdentity(ctx, alice.ID, "uid-a=", now)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.LinkVoiceIdentity(ctx, bob.ID, "uid-a=", now); !errors.Is(err, store.ErrVoiceIdentityTaken) {
		t.Errorf("link alice's identity to bob: err = %v, want ErrVoiceIdentityTaken", err)
	}
	if _, err := s.LinkVoiceIdentity(ctx, 999, "uid-z=", now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("link to an unknown User: err = %v, want ErrNotFound", err)
	}

	if err := s.UnlinkVoiceIdentity(ctx, bob.ID, vi.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unlink alice's identity as bob's: err = %v, want ErrNotFound", err)
	}
	if err := s.UnlinkVoiceIdentity(ctx, alice.ID, vi.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserByVoiceIdentity(ctx, "uid-a="); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("after unlink: err = %v, want ErrNotFound", err)
	}
}

func TestVoiceIdentitiesGoWithTheirUser(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	if _, err := s.CreateFirstOwner(ctx, "alice", "h", now); err != nil {
		t.Fatal(err)
	}
	bob, err := s.CreateUser(ctx, "bob", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkVoiceIdentity(ctx, bob.ID, "uid-b=", now); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	all, err := s.VoiceIdentities(ctx)
	if err != nil || len(all) != 0 {
		t.Errorf("VoiceIdentities = %+v, %v; want none", all, err)
	}
}
