package store_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

func sorted(ps []access.Permission) []access.Permission {
	out := slices.Clone(ps)
	slices.Sort(out)
	return out
}

func TestAFreshHostHasTheFourShippedRoles(t *testing.T) {
	s := openStore(t)
	roles, err := s.Roles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// PRD section 2, "Shipped Roles". The Guest Role's "now playing, help,
	// source link" are chat commands open to everyone, not Permissions.
	want := map[string][]access.Permission{
		"Admin": access.Catalogue(),
		"Curator": {
			access.LibraryView, access.LibraryAdd, access.LibraryEditOwn, access.LibraryDeleteOwn,
			access.PlaylistsCreate, access.PlaylistsEditOwn, access.PlaylistsDeleteOwn,
			access.PlaybackControl, access.QueueAdd, access.QueueAddFront, access.QueueManageOwn, access.QueueManageAny, access.PlaySound,
			access.InstanceConnect, access.StreamFromLinks, access.DownloadToLibrary, access.ManageSounds, access.AuthoriseCompanion,
		},
		"Listener": {
			access.LibraryView, access.QueueAdd, access.QueueManageOwn, access.PlaySound,
			access.StreamFromLinks, access.AuthoriseCompanion,
		},
		"Guest": {},
	}
	if len(roles) != len(want) {
		t.Fatalf("a fresh Host has %d Roles, want %d: %+v", len(roles), len(want), roles)
	}
	for _, r := range roles {
		perms, ok := want[r.Name]
		if !ok {
			t.Errorf("unexpected Role %q", r.Name)
			continue
		}
		if r.Shipped == "" {
			t.Errorf("Role %q isn't marked shipped", r.Name)
		}
		if !slices.Equal(sorted(r.Permissions), sorted(perms)) {
			t.Errorf("Role %q has %v, want %v", r.Name, sorted(r.Permissions), sorted(perms))
		}
	}
}

func TestAShippedRoleCanBeEditedButNotDeleted(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	curator := roleNamed(t, s, "Curator")

	edited, err := s.UpdateRole(ctx, curator.ID, "Programmer", []access.Permission{access.LibraryView})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Name != "Programmer" || !slices.Equal(edited.Permissions, []access.Permission{access.LibraryView}) || edited.Shipped != curator.Shipped {
		t.Errorf("edited Role = %+v", edited)
	}
	if err := s.DeleteRole(ctx, curator.ID); !errors.Is(err, store.ErrShippedRole) {
		t.Errorf("DeleteRole(Curator): err = %v, want ErrShippedRole", err)
	}
	if got, err := s.Role(ctx, curator.ID); err != nil || got.Name != "Programmer" {
		t.Errorf("after refused delete: %+v, %v", got, err)
	}
}

func TestACustomRoleCanBeCreatedEditedAndDeleted(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)

	r, err := s.CreateRole(ctx, "Moderator", []access.Permission{access.QueueManageAny, access.PlaybackControl}, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Shipped != "" || r.ID == 0 {
		t.Errorf("created Role = %+v", r)
	}
	if _, err := s.CreateRole(ctx, "moderator", nil, now); !errors.Is(err, store.ErrRoleNameTaken) {
		t.Errorf("second Moderator: err = %v, want ErrRoleNameTaken", err)
	}
	if _, err := s.UpdateRole(ctx, r.ID, "curator", nil); !errors.Is(err, store.ErrRoleNameTaken) {
		t.Errorf("renaming to an existing Role's name: err = %v, want ErrRoleNameTaken", err)
	}
	if _, err := s.UpdateRole(ctx, r.ID, "Mod", []access.Permission{access.QueueAdd}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Role(ctx, r.ID)
	if err != nil || got.Name != "Mod" || !slices.Equal(got.Permissions, []access.Permission{access.QueueAdd}) {
		t.Errorf("Role after edit = %+v, %v", got, err)
	}
	if err := s.DeleteRole(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Role(ctx, r.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted Role: err = %v, want ErrNotFound", err)
	}
	if err := s.DeleteRole(ctx, r.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleting it again: err = %v, want ErrNotFound", err)
	}
}

func roleNamed(t *testing.T, s *store.Store, name string) access.Role {
	t.Helper()
	roles, err := s.Roles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range roles {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no Role %q", name)
	return access.Role{}
}
