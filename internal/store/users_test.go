package store_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	return openStoreIn(t, t.TempDir())
}

// openStoreIn opens the store in dir, closing it when the test ends.
func openStoreIn(t *testing.T, dir string) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func TestTheFirstUserIsAnOwner(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)

	if has, err := s.HasUsers(ctx); err != nil || has {
		t.Fatalf("HasUsers on a fresh Host = %v, %v; want false", has, err)
	}
	u, err := s.CreateFirstOwner(ctx, "alice", "hash-a", now)
	if err != nil {
		t.Fatal(err)
	}
	if !u.Owner || u.Username != "alice" || u.ID == 0 {
		t.Errorf("first User = %+v, want an Owner named alice", u)
	}
	if has, err := s.HasUsers(ctx); err != nil || !has {
		t.Errorf("HasUsers after setup = %v, %v; want true", has, err)
	}
	got, err := s.UserByUsername(ctx, "ALICE")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != u.ID || got.PasswordHash != "hash-a" || !got.Owner {
		t.Errorf("UserByUsername = %+v, want %+v", got, u)
	}
}

func TestThereIsOnlyOneFirstUser(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)

	if _, err := s.CreateFirstOwner(ctx, "alice", "hash-a", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFirstOwner(ctx, "mallory", "hash-m", now); !errors.Is(err, store.ErrHasUsers) {
		t.Errorf("second CreateFirstOwner: err = %v, want ErrHasUsers", err)
	}
	if _, err := s.UserByUsername(ctx, "mallory"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("mallory exists after a refused setup: %v", err)
	}
}

func TestConcurrentFirstSignUpsMakeOneOwner(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)

	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Go(func() {
			_, errs[i] = s.CreateFirstOwner(ctx, "user"+string(rune('a'+i)), "hash", now)
		})
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, store.ErrHasUsers):
			t.Errorf("unexpected error: %v", err)
		}
	}
	if won != 1 {
		t.Errorf("%d first Users were created, want 1", won)
	}
}

func TestAnUnknownUsernameIsNotFound(t *testing.T) {
	if _, err := openStore(t).UserByUsername(t.Context(), "nobody"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestASessionNamesItsUserUntilItExpires(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	u, err := s.CreateFirstOwner(ctx, "alice", "hash-a", now)
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.CreateSession(ctx, u.ID, now, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(token) < 32 {
		t.Errorf("token %q is too short to be unguessable", token)
	}

	got, err := s.SessionUser(ctx, token, now.Add(59*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != u.ID || !got.Owner {
		t.Errorf("SessionUser = %+v, want %+v", got, u)
	}
	if _, err := s.SessionUser(ctx, token, now.Add(time.Hour)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("expired session: err = %v, want ErrNotFound", err)
	}
}

func TestADeletedSessionIsGone(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	u, err := s.CreateFirstOwner(ctx, "alice", "hash-a", now)
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.CreateSession(ctx, u.ID, now, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateSession(ctx, u.ID, now, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if token == other {
		t.Fatal("two sessions got the same token")
	}

	if err := s.DeleteSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionUser(ctx, token, now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted session: err = %v, want ErrNotFound", err)
	}
	if _, err := s.SessionUser(ctx, other, now); err != nil {
		t.Errorf("signing out one session ended another: %v", err)
	}
}

func TestAnUnknownSessionIsNotFound(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	for _, token := range []string{"", "nope", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"} {
		if _, err := s.SessionUser(ctx, token, now); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("SessionUser(%q): err = %v, want ErrNotFound", token, err)
		}
	}
}

func TestUsernamesAreUniqueIgnoringCase(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	if _, err := s.CreateFirstOwner(ctx, "alice", "hash-a", now); err != nil {
		t.Fatal(err)
	}
	bob, err := s.CreateUser(ctx, "bob", "hash-b", now)
	if err != nil {
		t.Fatal(err)
	}
	if bob.Owner {
		t.Error("CreateUser made an Owner")
	}
	if got, err := s.UserByUsername(ctx, "Bob"); err != nil || got.ID != bob.ID || got.Owner {
		t.Errorf("UserByUsername(Bob) = %+v, %v", got, err)
	}
	if _, err := s.CreateUser(ctx, "Alice", "hash-x", now); !errors.Is(err, store.ErrUsernameTaken) {
		t.Errorf("CreateUser(Alice): err = %v, want ErrUsernameTaken", err)
	}
}

func TestUsersAreListedAndFoundByID(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	bob, err := s.CreateUser(ctx, "bob", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	users, err := s.Users(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 || users[0].ID != alice.ID || users[1].ID != bob.ID {
		t.Errorf("Users = %+v, want alice then bob", users)
	}
	if got, err := s.User(ctx, bob.ID); err != nil || got.Username != "bob" {
		t.Errorf("User(bob) = %+v, %v", got, err)
	}
	if _, err := s.User(ctx, 999); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("User(999): err = %v, want ErrNotFound", err)
	}
}

func TestTheLastOwnerCantBeRemovedOrDemoted(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	bob, _ := s.CreateUser(ctx, "bob", "h", now)

	if err := s.SetOwner(ctx, alice.ID, false); !errors.Is(err, store.ErrLastOwner) {
		t.Errorf("demoting the only Owner: err = %v, want ErrLastOwner", err)
	}
	if err := s.DeleteUser(ctx, alice.ID); !errors.Is(err, store.ErrLastOwner) {
		t.Errorf("deleting the only Owner: err = %v, want ErrLastOwner", err)
	}

	if err := s.SetOwner(ctx, bob.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetOwner(ctx, alice.ID, false); err != nil {
		t.Fatalf("demoting one of two Owners: %v", err)
	}
	if err := s.DeleteUser(ctx, bob.ID); !errors.Is(err, store.ErrLastOwner) {
		t.Errorf("deleting the new only Owner: err = %v, want ErrLastOwner", err)
	}
	if err := s.DeleteUser(ctx, alice.ID); err != nil {
		t.Fatalf("deleting a User who is no longer an Owner: %v", err)
	}
	if err := s.SetOwner(ctx, alice.ID, true); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SetOwner on a deleted User: err = %v, want ErrNotFound", err)
	}
}

func TestOwnersCantAllBeDemotedAtOnce(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	bob, _ := s.CreateUser(ctx, "bob", "h", now)
	if err := s.SetOwner(ctx, bob.ID, true); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, id := range []int64{alice.ID, bob.ID} {
		wg.Go(func() { errs[i] = s.DeleteUser(ctx, id) })
	}
	wg.Wait()
	if has, _ := s.HasUsers(ctx); !has {
		t.Fatalf("both Owners were deleted: %v", errs)
	}
}
