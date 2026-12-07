package store_test

import (
	"errors"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestAFreshHostGrantsTheGuestRoleToGuests(t *testing.T) {
	s := openStore(t)
	grants, err := s.Grants(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	guest := roleNamed(t, s, "Guest")
	if len(grants) != 1 || grants[0].Role != guest.ID || grants[0].Subject.Kind != access.SubjectGuests || grants[0].Instance != 0 {
		t.Errorf("Grants on a fresh Host = %+v, want the Guest Role Host-wide for Guests", grants)
	}
}

func TestGrantsAreSavedAndDeleted(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	alice, err := s.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	in := createInstance(t, s)
	curator := roleNamed(t, s, "Curator")

	toAlice, err := s.CreateGrant(ctx, access.Grant{Role: curator.ID, Subject: access.Subject{Kind: access.SubjectUser, User: alice.ID}}, now)
	if err != nil {
		t.Fatal(err)
	}
	toGroup, err := s.CreateGrant(ctx, access.Grant{
		Role:     curator.ID,
		Subject:  access.Subject{Kind: access.SubjectServerGroup, VoiceServer: "TS.Example.org", ServerGroup: 7},
		Instance: in.ID,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if toGroup.Subject.VoiceServer != "ts.example.org:9987" {
		t.Errorf("Voice server saved as %q, want it normalised", toGroup.Subject.VoiceServer)
	}
	if _, err := s.CreateGrant(ctx, access.Grant{Role: curator.ID, Subject: access.Subject{Kind: access.SubjectUser, User: alice.ID}}, now); !errors.Is(err, store.ErrGrantExists) {
		t.Errorf("the same Grant twice: err = %v, want ErrGrantExists", err)
	}

	grants, err := s.Grants(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) != 3 || grants[1] != toAlice || grants[2] != toGroup {
		t.Errorf("Grants = %+v, want the Guests' plus %+v and %+v", grants, toAlice, toGroup)
	}

	if err := s.DeleteGrant(ctx, toAlice.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteGrant(ctx, toAlice.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleting it again: err = %v, want ErrNotFound", err)
	}
}

func TestAGrantMustNameSomethingThatExists(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	curator := roleNamed(t, s, "Curator")
	for name, g := range map[string]access.Grant{
		"unknown Role":     {Role: 999, Subject: access.Subject{Kind: access.SubjectGuests}},
		"unknown User":     {Role: curator.ID, Subject: access.Subject{Kind: access.SubjectUser, User: 999}},
		"unknown Instance": {Role: curator.ID, Subject: access.Subject{Kind: access.SubjectGuests}, Instance: 999},
	} {
		if _, err := s.CreateGrant(ctx, g, now); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
}

func TestAServerGroupGrantNeedsAVoiceServer(t *testing.T) {
	s := openStore(t)
	curator := roleNamed(t, s, "Curator")
	_, err := s.CreateGrant(t.Context(), access.Grant{Role: curator.ID, Subject: access.Subject{Kind: access.SubjectServerGroup, ServerGroup: 7}}, now)
	if !errors.Is(err, store.ErrNoVoiceServer) {
		t.Errorf("err = %v, want ErrNoVoiceServer", err)
	}
}

func TestGrantsGoWithTheirRoleUserOrInstance(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	owner, _ := s.CreateFirstOwner(ctx, "alice", "h", now)
	bob, err := s.CreateUser(ctx, "bob", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	in := createInstance(t, s)
	mod, err := s.CreateRole(ctx, "Moderator", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	curator := roleNamed(t, s, "Curator")
	for _, g := range []access.Grant{
		{Role: mod.ID, Subject: access.Subject{Kind: access.SubjectUser, User: owner.ID}},
		{Role: curator.ID, Subject: access.Subject{Kind: access.SubjectUser, User: bob.ID}},
		{Role: curator.ID, Subject: access.Subject{Kind: access.SubjectGuests}, Instance: in.ID},
	} {
		if _, err := s.CreateGrant(ctx, g, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteRole(ctx, mod.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInstance(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	grants, err := s.Grants(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) != 1 {
		t.Errorf("Grants = %+v, want only the Guests' Host-wide one", grants)
	}
}

func createInstance(t *testing.T, s *store.Store) store.Instance {
	t.Helper()
	in, err := s.CreateInstance(t.Context(), lounge, store.InstanceIdentity{Secret: "s", Public: "p"}, now)
	if err != nil {
		t.Fatal(err)
	}
	return in
}
