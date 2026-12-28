package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// onTeamSpeak is the Voice identity with that UID on TeamSpeak 3.
func onTeamSpeak(uid string) voice.IdentityKey { return voice.TeamSpeak3.IdentityKey("", uid) }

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
	u, err := s.RedeemLinkCode(ctx, typed, onTeamSpeak("uid-alice="), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != alice.ID {
		t.Errorf("redeemed for User %d, want %d", u.ID, alice.ID)
	}
	got, err := s.UserByVoiceIdentity(ctx, onTeamSpeak("uid-alice="))
	if err != nil || got.ID != alice.ID {
		t.Errorf("UserByVoiceIdentity = %+v, %v; want alice", got, err)
	}
	ids, err := s.UserVoiceIdentities(ctx, alice.ID)
	if err != nil || len(ids) != 1 || ids[0].UID != "uid-alice=" {
		t.Errorf("UserVoiceIdentities = %+v, %v; want uid-alice=", ids, err)
	}

	// A code works once.
	if _, err := s.RedeemLinkCode(ctx, code, onTeamSpeak("uid-other="), now.Add(time.Minute)); !errors.Is(err, store.ErrNotFound) {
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
	if _, err := s.RedeemLinkCode(ctx, old, onTeamSpeak("uid-a="), expires); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("redeem at expiry: err = %v, want ErrNotFound", err)
	}

	first, _, _ := s.CreateLinkCode(ctx, alice.ID, now)
	second, _, _ := s.CreateLinkCode(ctx, alice.ID, now)
	if _, err := s.RedeemLinkCode(ctx, first, onTeamSpeak("uid-a="), now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("redeem a replaced code: err = %v, want ErrNotFound", err)
	}
	if _, err := s.RedeemLinkCode(ctx, second, onTeamSpeak("uid-a="), now); err != nil {
		t.Errorf("redeem the newest code: %v", err)
	}
	if _, err := s.RedeemLinkCode(ctx, "", onTeamSpeak("uid-a="), now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("redeem an empty code: err = %v, want ErrNotFound", err)
	}
}

func TestRedeemingMovesAVoiceIdentityToTheCodesUser(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	bob, _ := s.CreateUser(ctx, "bob", "h", now)
	if _, err := s.LinkVoiceIdentity(ctx, alice.ID, onTeamSpeak("uid-shared="), now); err != nil {
		t.Fatal(err)
	}

	code, _, _ := s.CreateLinkCode(ctx, bob.ID, now)
	if _, err := s.RedeemLinkCode(ctx, code, onTeamSpeak("uid-shared="), now); err != nil {
		t.Fatal(err)
	}

	if u, err := s.UserByVoiceIdentity(ctx, onTeamSpeak("uid-shared=")); err != nil || u.ID != bob.ID {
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
	vi, err := s.LinkVoiceIdentity(ctx, alice.ID, onTeamSpeak("uid-a="), now)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.LinkVoiceIdentity(ctx, bob.ID, onTeamSpeak("uid-a="), now); !errors.Is(err, store.ErrVoiceIdentityTaken) {
		t.Errorf("link alice's identity to bob: err = %v, want ErrVoiceIdentityTaken", err)
	}
	if _, err := s.LinkVoiceIdentity(ctx, 999, onTeamSpeak("uid-z="), now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("link to an unknown User: err = %v, want ErrNotFound", err)
	}

	if err := s.UnlinkVoiceIdentity(ctx, bob.ID, vi.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unlink alice's identity as bob's: err = %v, want ErrNotFound", err)
	}
	if err := s.UnlinkVoiceIdentity(ctx, alice.ID, vi.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserByVoiceIdentity(ctx, onTeamSpeak("uid-a=")); !errors.Is(err, store.ErrNotFound) {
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
	if _, err := s.LinkVoiceIdentity(ctx, bob.ID, onTeamSpeak("uid-b="), now); err != nil {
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

func TestAnEqualUIDElsewhereIsAnotherVoiceIdentity(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	const uid = "1234567890"
	home := voice.Fluxer.IdentityKey("https://fluxer.example.org", uid)
	keys := []voice.IdentityKey{
		onTeamSpeak(uid),
		home,
		voice.Fluxer.IdentityKey("https://fluxer.example.com", uid),
		voice.Fluxer.IdentityKey("http://fluxer.example.org", uid),
		voice.Fluxer.IdentityKey("https://fluxer.example.org:8443", uid),
	}
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	if _, err := s.LinkVoiceIdentity(ctx, alice.ID, home, now); err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		u, err := s.UserByVoiceIdentity(ctx, k)
		if k == home && (err != nil || u.ID != alice.ID) || k != home && !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%+v with only %+v linked = %+v, %v", k, home, u, err)
		}
	}

	// Each can be another User's, by code and by hand, and none moves.
	users := map[voice.IdentityKey]int64{home: alice.ID}
	for i, k := range keys {
		if k == home {
			continue
		}
		u, err := s.CreateUser(ctx, "user"+string(rune('a'+i)), "h", now)
		if err != nil {
			t.Fatal(err)
		}
		users[k] = u.ID
		if i%2 == 0 {
			code, _, err := s.CreateLinkCode(ctx, u.ID, now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.RedeemLinkCode(ctx, code, k, now); err != nil {
				t.Fatal(err)
			}
		} else if _, err := s.LinkVoiceIdentity(ctx, u.ID, k, now); err != nil {
			t.Fatal(err)
		}
	}
	for k, want := range users {
		if u, err := s.UserByVoiceIdentity(ctx, k); err != nil || u.ID != want {
			t.Errorf("%+v is %+v's, %v; want User %d's", k, u, err, want)
		}
	}

	// Unlinking one leaves the others.
	ids, err := s.UserVoiceIdentities(ctx, alice.ID)
	if err != nil || len(ids) != 1 || ids[0].IdentityKey != home {
		t.Fatalf("alice's Voice identities = %+v, %v; want %+v", ids, err, home)
	}
	if err := s.UnlinkVoiceIdentity(ctx, alice.ID, ids[0].ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.VoiceIdentities(ctx); len(all) != len(keys)-1 {
		t.Errorf("Voice identities after unlinking one = %+v, want %d", all, len(keys)-1)
	}
}

func TestAnIncompleteVoiceIdentityIsNeverLinkedOrFound(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	code, _, err := s.CreateLinkCode(ctx, alice.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []voice.IdentityKey{{}, onTeamSpeak(""), voice.Fluxer.IdentityKey("", "501")} {
		if _, err := s.LinkVoiceIdentity(ctx, alice.ID, k, now); err == nil {
			t.Errorf("linked %+v by hand", k)
		}
		if _, err := s.RedeemLinkCode(ctx, code, k, now); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("link %+v with a code: err = %v, want ErrNotFound", k, err)
		}
		if _, err := s.UserByVoiceIdentity(ctx, k); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("look up %+v: err = %v, want ErrNotFound", k, err)
		}
	}
}
