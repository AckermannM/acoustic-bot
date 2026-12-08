package store_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestTheActivityLogListsEntriesNewestFirst(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, err := s.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	signIn := activity.Entry{At: now, UserID: alice.ID, Actor: "alice", Action: activity.SignedIn}
	skip := activity.Entry{At: now.Add(time.Minute), Actor: "Guest Gary", Action: activity.QueueSkipped, Subject: "Song 2", Instance: "Lounge"}
	for _, e := range []activity.Entry{signIn, skip} {
		if err := s.RecordActivity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.Activity(ctx, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("Activity = %+v, want 2 entries", got)
	}
	skip.ID, signIn.ID = got[0].ID, got[1].ID
	if got[0] != skip || got[1] != signIn {
		t.Errorf("Activity = %+v, want %+v then %+v", got, skip, signIn)
	}

	older, err := s.Activity(ctx, got[0].ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(older) != 1 || older[0] != signIn {
		t.Errorf("Activity before the newest = %+v, want only %+v", older, signIn)
	}
	if first, err := s.Activity(ctx, 0, 1); err != nil || len(first) != 1 || first[0] != skip {
		t.Errorf("Activity limited to 1 = %+v, %v; want %+v", first, err, skip)
	}
}

func TestAnEntryOutlivesItsUser(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	if _, err := s.CreateFirstOwner(ctx, "alice", "h", now); err != nil {
		t.Fatal(err)
	}
	bob, err := s.CreateUser(ctx, "bob", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordActivity(ctx, activity.Entry{At: now, UserID: bob.ID, Actor: "bob", Action: activity.SignedIn}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.Activity(ctx, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Actor != "bob" || got[0].UserID != 0 {
		t.Errorf("Activity = %+v, want bob's sign-in, no longer tied to a User", got)
	}
}

func TestEntriesAreKept30DaysUnlessTheHostSaysOtherwise(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	if days, err := s.ActivityRetention(ctx); err != nil || days != 30 {
		t.Fatalf("retention on a fresh Host = %d days, %v; want 30", days, err)
	}
	day := 24 * time.Hour
	for _, age := range []time.Duration{31 * day, 29 * day, 9 * day} {
		e := activity.Entry{At: now.Add(-age), Actor: "alice", Action: activity.SignedIn, Subject: age.String()}
		if err := s.RecordActivity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	subjects := func() []string {
		t.Helper()
		got, err := s.Activity(ctx, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, e := range got {
			out = append(out, e.Subject)
		}
		return out
	}

	if err := s.PruneActivity(ctx, now); err != nil {
		t.Fatal(err)
	}
	if got := subjects(); !slices.Equal(got, []string{"216h0m0s", "696h0m0s"}) {
		t.Errorf("after pruning, kept %v, want the entries 9 and 29 days old", got)
	}

	if err := s.SetActivityRetention(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if days, err := s.ActivityRetention(ctx); err != nil || days != 10 {
		t.Errorf("retention = %d days, %v; want 10", days, err)
	}
	if err := s.PruneActivity(ctx, now); err != nil {
		t.Fatal(err)
	}
	if got := subjects(); !slices.Equal(got, []string{"216h0m0s"}) {
		t.Errorf("with 10 days' retention, kept %v, want only the entry 9 days old", got)
	}

	for _, days := range []int{0, -1, 3651} {
		if err := s.SetActivityRetention(ctx, days); !errors.Is(err, store.ErrRetentionOutOfRange) {
			t.Errorf("retention of %d days: err = %v, want ErrRetentionOutOfRange", days, err)
		}
	}
}
