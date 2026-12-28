package access_test

import (
	"slices"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

const (
	curator  = 1
	listener = 2
	guest    = 3
	admin    = 4

	alice = 10
	bob   = 11
)

var lobby = access.Instance{ID: 100, Platform: voice.TeamSpeak3, VoiceServer: "ts.example.org"}

func policy(grants ...access.Grant) access.Policy {
	return access.Policy{
		Roles: []access.Role{
			{ID: curator, Name: "Curator", Permissions: []access.Permission{access.LibraryView, access.LibraryAdd, access.PlaybackControl, access.PlaySound}},
			{ID: listener, Name: "Listener", Permissions: []access.Permission{access.LibraryView, access.PlaySound}},
			{ID: guest, Name: "Guest", Permissions: []access.Permission{access.PlaySound}},
			{ID: admin, Name: "Admin", Permissions: access.Catalogue()},
		},
		Grants: grants,
	}
}

func toUser(role, user, instance int64) access.Grant {
	return access.Grant{Role: role, Subject: access.Subject{Kind: access.SubjectUser, User: user}, Instance: instance}
}

func toGroup(role int64, server string, group, instance int64) access.Grant {
	return access.Grant{Role: role, Subject: access.Subject{Kind: access.SubjectServerGroup, Platform: voice.TeamSpeak3, VoiceServer: server, ServerGroup: group}, Instance: instance}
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
		access.LibraryView, access.LibraryAdd, access.PlaybackControl, access.PlaySound)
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
		access.LibraryView, access.PlaySound, access.PlaybackControl)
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
		access.StreamFromLinks, access.PlaybackControl, access.PlaySound,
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
		access.LibraryView, access.LibraryAdd, access.PlaybackControl, access.PlaySound)
	assertExactly(t, p.On(inGroup, access.Instance{ID: 101, Platform: voice.TeamSpeak3, VoiceServer: "other.example.org"}))
	assertExactly(t, p.On(access.Principal{User: alice, ServerGroups: []int64{8}}, lobby))
	// Server groups are only known on an Instance's Voice server.
	assertExactly(t, p.Host(inGroup))
}

func TestAnInstanceScopedServerGroupGrantAppliesOnlyOnThatInstance(t *testing.T) {
	p := policy(toGroup(curator, "ts.example.org", 7, lobby.ID))
	inGroup := access.Principal{ServerGroups: []int64{7}}
	assertExactly(t, p.On(inGroup, lobby), access.PlaybackControl, access.PlaySound)
	assertExactly(t, p.On(inGroup, access.Instance{ID: 101, Platform: voice.TeamSpeak3, VoiceServer: "ts.example.org"}))
}

func TestAServerGroupGrantNeverAppliesOnAnotherVoicePlatform(t *testing.T) {
	p := policy(
		toGuests(guest, 0),
		toGroup(curator, "voice.example.org", 7, 0),
		toGroup(curator, "voice.example.org", 7, 101),
	)
	inGroup := access.Principal{ServerGroups: []int64{7}}
	// The address and even the group's ID may be the same.
	fluxer := access.Instance{ID: 101, Platform: voice.Fluxer, VoiceServer: "voice.example.org:9987"}
	assertExactly(t, p.On(inGroup, fluxer), access.PlaySound)
	fluxer.VoiceServer = "voice.example.org"
	assertExactly(t, p.On(inGroup, fluxer), access.PlaySound)
}

func TestSomeoneWhoIsNeitherAUserNorInAGrantedServerGroupIsAGuest(t *testing.T) {
	p := policy(
		toGuests(guest, 0),
		toGuests(listener, lobby.ID),
		toGroup(curator, "ts.example.org", 7, 0),
	)
	stranger := access.Principal{ServerGroups: []int64{8}}
	assertExactly(t, p.On(stranger, lobby), access.PlaySound)
	// Elsewhere only the Host-wide Guest Grant applies.
	other := access.Instance{ID: 101, Platform: voice.TeamSpeak3, VoiceServer: "ts.example.org"}
	assertExactly(t, p.On(stranger, other), access.PlaySound)

	// A recognised User isn't a Guest, nor is someone a server-group Grant
	// covers.
	assertExactly(t, p.On(access.Principal{User: alice}, lobby))
	assertExactly(t, p.On(access.Principal{ServerGroups: []int64{7}}, lobby),
		access.LibraryView, access.LibraryAdd, access.PlaybackControl, access.PlaySound)
	// Guests have no Host.
	assertExactly(t, p.Host(stranger))
}
