package access_test

import (
	"slices"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/access"
)

const (
	curator  = 1
	listener = 2
	guest    = 3
	admin    = 4

	alice = 10
	bob   = 11
)

var lobby = access.Instance{ID: 100, VoiceServer: "ts.example.org"}

func policy(grants ...access.Grant) access.Policy {
	return access.Policy{
		Roles: []access.Role{
			{ID: curator, Name: "Curator", Permissions: []access.Permission{access.LibraryView, access.LibraryAdd, access.PlaybackControl, access.QueueAdd}},
			{ID: listener, Name: "Listener", Permissions: []access.Permission{access.LibraryView, access.QueueAdd}},
			{ID: guest, Name: "Guest", Permissions: []access.Permission{access.QueueAdd}},
			{ID: admin, Name: "Admin", Permissions: access.Catalogue()},
		},
		Grants: grants,
	}
}

func toUser(role, user, instance int64) access.Grant {
	return access.Grant{Role: role, Subject: access.Subject{Kind: access.SubjectUser, User: user}, Instance: instance}
}

func toGroup(role int64, server string, group, instance int64) access.Grant {
	return access.Grant{Role: role, Subject: access.Subject{Kind: access.SubjectServerGroup, VoiceServer: server, ServerGroup: group}, Instance: instance}
}

func toGuests(role, instance int64) access.Grant {
	return access.Grant{Role: role, Subject: access.Subject{Kind: access.SubjectGuests}, Instance: instance}
}

func assertExactly(t *testing.T, got access.Set, want ...access.Permission) {
	t.Helper()
	slices.Sort(want)
	have := got.List()
	slices.Sort(have)
	if !slices.Equal(have, want) {
		t.Errorf("Permissions = %v, want %v", have, want)
	}
}

func TestAHostWideGrantGivesAUserItsRolesPermissionsOnTheHost(t *testing.T) {
	p := policy(toUser(curator, alice, 0))
	assertExactly(t, p.Host(access.Principal{User: alice}),
		access.LibraryView, access.LibraryAdd, access.PlaybackControl, access.QueueAdd)
	assertExactly(t, p.Host(access.Principal{User: bob}))
}

func TestOnAnInstanceAUserHoldsTheUnionOfHostWideAndThatInstancesGrants(t *testing.T) {
	p := policy(
		toUser(listener, alice, 0),
		toUser(curator, alice, lobby.ID),
		toUser(admin, alice, 999), // another Instance
	)
	// Curator on the lobby adds only its Instance-level Permissions:
	// PlaybackControl, not LibraryAdd.
	assertExactly(t, p.On(access.Principal{User: alice}, lobby),
		access.LibraryView, access.QueueAdd, access.PlaybackControl)
}

func TestAnInstanceScopedGrantConfersOnlyInstanceLevelPermissions(t *testing.T) {
	p := policy(toUser(admin, alice, lobby.ID))
	got := p.On(access.Principal{User: alice}, lobby)
	for _, perm := range access.Catalogue() {
		if got.Has(perm) != access.InstanceLevel(perm) {
			t.Errorf("Has(%q) = %v, want %v", perm, got.Has(perm), access.InstanceLevel(perm))
		}
	}
	// PRD section 2 marks these ⓘ.
	want := []access.Permission{
		access.StreamFromLinks, access.PlaybackControl, access.QueueAdd, access.QueueAddFront,
		access.QueueManageOwn, access.QueueManageAny, access.PlaySound,
		access.InstanceConnect, access.InstanceSettings,
	}
	assertExactly(t, got, want...)
	assertExactly(t, p.Host(access.Principal{User: alice}))
}

func TestAnOwnerHoldsEveryPermissionOnEveryInstance(t *testing.T) {
	got := policy().On(access.Principal{Owner: true, User: alice}, lobby)
	assertExactly(t, got, access.Catalogue()...)
}

func TestAServerGroupGrantAppliesOnlyOnItsVoiceServer(t *testing.T) {
	p := policy(toGroup(curator, "TS.example.org:9987", 7, 0))
	inGroup := access.Principal{User: alice, ServerGroups: []int64{6, 7}}

	// "TS.example.org:9987" and "ts.example.org" name the same Voice server.
	assertExactly(t, p.On(inGroup, lobby),
		access.LibraryView, access.LibraryAdd, access.PlaybackControl, access.QueueAdd)
	assertExactly(t, p.On(inGroup, access.Instance{ID: 101, VoiceServer: "other.example.org"}))
	assertExactly(t, p.On(access.Principal{User: alice, ServerGroups: []int64{8}}, lobby))
	// Server groups are only known on an Instance's Voice server.
	assertExactly(t, p.Host(inGroup))
}

func TestAnInstanceScopedServerGroupGrantAppliesOnlyOnThatInstance(t *testing.T) {
	p := policy(toGroup(curator, "ts.example.org", 7, lobby.ID))
	inGroup := access.Principal{ServerGroups: []int64{7}}
	assertExactly(t, p.On(inGroup, lobby), access.PlaybackControl, access.QueueAdd)
	assertExactly(t, p.On(inGroup, access.Instance{ID: 101, VoiceServer: "ts.example.org"}))
}

func TestSomeoneWhoIsNeitherAUserNorInAGrantedServerGroupIsAGuest(t *testing.T) {
	p := policy(
		toGuests(guest, 0),
		toGuests(listener, lobby.ID),
		toGroup(curator, "ts.example.org", 7, 0),
	)
	stranger := access.Principal{ServerGroups: []int64{8}}
	assertExactly(t, p.On(stranger, lobby), access.QueueAdd)
	// Elsewhere only the Host-wide Guest Grant applies.
	other := access.Instance{ID: 101, VoiceServer: "ts.example.org"}
	assertExactly(t, p.On(stranger, other), access.QueueAdd)

	// A recognised User isn't a Guest, nor is someone a server-group Grant
	// covers.
	assertExactly(t, p.On(access.Principal{User: alice}, lobby))
	assertExactly(t, p.On(access.Principal{ServerGroups: []int64{7}}, lobby),
		access.LibraryView, access.LibraryAdd, access.PlaybackControl, access.QueueAdd)
	// Guests have no Host.
	assertExactly(t, p.Host(stranger))
}
