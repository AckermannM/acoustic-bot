package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestInvitesResetLinksAndEmailConfirmationsExpire(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	expires := now.Add(time.Hour)

	_, invite, err := s.CreateInvite(ctx, "", alice.ID, now, expires)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Invites(ctx, expires); len(got) != 0 {
		t.Errorf("invites listed at expiry: %+v", got)
	}
	if _, err := s.AcceptInvite(ctx, invite, "dave", "h", expires); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("accept at expiry: err = %v, want ErrNotFound", err)
	}

	reset, err := s.CreatePasswordReset(ctx, alice.ID, store.ResetIssued, now, expires)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetPassword(ctx, reset, "h2", expires); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("reset at expiry: err = %v, want ErrNotFound", err)
	}

	confirm, err := s.StartEmailChange(ctx, alice.ID, "alice@example.org", now, expires)
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := s.UserEmail(ctx, alice.ID, expires); e.Pending != "" {
		t.Errorf("pending at expiry = %q, want none", e.Pending)
	}
	if _, err := s.ConfirmEmail(ctx, confirm, expires); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("confirm at expiry: err = %v, want ErrNotFound", err)
	}
}

func TestARefusedKindOfResetLinkIsKeptForLater(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	token, err := s.CreatePasswordReset(ctx, alice.ID, store.ResetByEmail, now, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetPassword(ctx, token, "h2", now, store.ResetByEmail); !errors.Is(err, store.ErrResetRefused) {
		t.Errorf("an emailed link with those refused: err = %v, want ErrResetRefused", err)
	}
	if _, err := s.ResetPassword(ctx, token, "h2", now, store.ResetByChat); err != nil {
		t.Errorf("the same link with only chat links refused: %v", err)
	}
}

func TestAnEmailInviteToATakenAddressStillCreatesTheUser(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	token, _ := s.StartEmailChange(ctx, alice.ID, "shared@example.org", now, now.Add(time.Hour))
	if _, err := s.ConfirmEmail(ctx, token, now); err != nil {
		t.Fatal(err)
	}
	_, invite, _ := s.CreateInvite(ctx, "SHARED@example.org", alice.ID, now, now.Add(time.Hour))

	dave, err := s.AcceptInvite(ctx, invite, "dave", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := s.UserEmail(ctx, dave.ID, now); e.Address != "" {
		t.Errorf("dave's address = %q, want none: alice has it", e.Address)
	}
}
