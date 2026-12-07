package access_test

import (
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/access"
)

func TestAnOwnerHoldsEveryPermissionWithNoGrants(t *testing.T) {
	owner := access.Effective(access.Principal{UserID: 1, Owner: true})
	// PRD section 2: Library 7, Links 2, Playlists 5, Playback 6, Sounds 1,
	// Instance 2, Host admin 5, Companion Apps 1.
	if len(access.Catalogue()) != 29 {
		t.Fatalf("catalogue has %d Permissions, want 29", len(access.Catalogue()))
	}
	for _, p := range access.Catalogue() {
		if !owner.Has(p) {
			t.Errorf("Owner lacks %q", p)
		}
	}
}

func TestAUserWithoutGrantsHoldsNoPermission(t *testing.T) {
	user := access.Effective(access.Principal{UserID: 2})
	for _, p := range access.Catalogue() {
		if user.Has(p) {
			t.Errorf("User without Grants holds %q", p)
		}
	}
}

func TestTheCatalogueNamesEachPermissionOnce(t *testing.T) {
	seen := map[access.Permission]bool{}
	for _, p := range access.Catalogue() {
		if p == "" || seen[p] {
			t.Errorf("Permission %q is empty or listed twice", p)
		}
		seen[p] = true
	}
	for _, p := range []access.Permission{access.LibraryView, access.ManageUsers, access.PairEgress, access.QueueManageAny} {
		if !seen[p] {
			t.Errorf("catalogue lacks %q", p)
		}
	}
}
