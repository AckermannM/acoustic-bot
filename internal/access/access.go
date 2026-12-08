// Package access holds the Permission catalogue and decides which
// Permissions a User holds.
//
// Permissions come from Roles handed out through Grants (PRD section 2);
// an Owner holds every Permission regardless of Grants. A Policy holds the
// Host's Roles and Grants and answers what someone may do on the Host or on
// one Instance.
package access

import "slices"

// Permission is the right to do one specific thing on a Host or an
// Instance. Its value is a stable name used in the API and the database.
type Permission string

// The Permission catalogue of PRD section 2. Instance-level Permissions
// (marked ⓘ in the PRD) are noted.
const (
	LibraryView      Permission = "library.view"
	LibraryAdd       Permission = "library.add"
	LibraryEditOwn   Permission = "library.edit.own"
	LibraryEditAny   Permission = "library.edit.any"
	LibraryDeleteOwn Permission = "library.delete.own"
	LibraryDeleteAny Permission = "library.delete.any"
	LibraryFolders   Permission = "library.folders"

	StreamFromLinks   Permission = "links.stream" // ⓘ
	DownloadToLibrary Permission = "links.download"

	PlaylistsCreate    Permission = "playlists.create"
	PlaylistsEditOwn   Permission = "playlists.edit.own"
	PlaylistsEditAny   Permission = "playlists.edit.any"
	PlaylistsDeleteOwn Permission = "playlists.delete.own"
	PlaylistsDeleteAny Permission = "playlists.delete.any"

	// PlaybackControl runs the bot: play, pause, stop, skip, seek, repeat,
	// volume, and every Queue change, whoever added the item. Queueing
	// starts playback while nothing plays, so no lesser Permission may
	// queue.
	PlaybackControl Permission = "playback.control" // ⓘ
	PlaySound       Permission = "sounds.play"      // ⓘ

	ManageSounds Permission = "sounds.manage"

	InstanceConnect  Permission = "instance.connect"  // ⓘ connect, disconnect, move
	InstanceSettings Permission = "instance.settings" // ⓘ

	ManageInstances    Permission = "instances.manage" // create and delete
	ManageUsers        Permission = "users.manage"
	ManageRoles        Permission = "roles.manage" // Roles and Grants
	EditHostSettings   Permission = "host.settings"
	PairEgress         Permission = "egress.pair"
	AuthoriseCompanion Permission = "companion.authorise" // my own Companion Apps
)

var catalogue = []Permission{
	LibraryView, LibraryAdd, LibraryEditOwn, LibraryEditAny, LibraryDeleteOwn, LibraryDeleteAny, LibraryFolders,
	StreamFromLinks, DownloadToLibrary,
	PlaylistsCreate, PlaylistsEditOwn, PlaylistsEditAny, PlaylistsDeleteOwn, PlaylistsDeleteAny,
	PlaybackControl, PlaySound,
	ManageSounds,
	InstanceConnect, InstanceSettings,
	ManageInstances, ManageUsers, ManageRoles, EditHostSettings, PairEgress,
	AuthoriseCompanion,
}

// instanceLevel holds the Permissions marked ⓘ in the PRD: the only ones an
// Instance-scoped Grant confers.
var instanceLevel = map[Permission]bool{
	StreamFromLinks: true,
	PlaybackControl: true, PlaySound: true,
	InstanceConnect: true, InstanceSettings: true,
}

// InstanceLevel reports whether p is an Instance-level Permission, which an
// Instance-scoped Grant can confer.
func InstanceLevel(p Permission) bool { return instanceLevel[p] }

// Valid reports whether p is in the catalogue.
func Valid(p Permission) bool { return slices.Contains(catalogue, p) }

// Ordered returns the catalogue's Permissions that are in ps, once each,
// in catalogue order. Names outside the catalogue are dropped.
func Ordered(ps []Permission) []Permission {
	out := []Permission{}
	for _, p := range catalogue {
		if slices.Contains(ps, p) {
			out = append(out, p)
		}
	}
	return out
}

// Catalogue returns every Permission, in the PRD's order.
func Catalogue() []Permission {
	return append([]Permission(nil), catalogue...)
}

// Principal is who is asking.
type Principal struct {
	Owner bool
	// User is the recognised User, or 0 for someone who isn't one.
	User int64
	// ServerGroups are the TS server groups who is in on the Voice server
	// of the Instance asked about. They count only on an Instance.
	ServerGroups []int64
}

// Set is a set of Permissions.
type Set struct {
	all bool
	has map[Permission]bool
}

// Has reports whether s holds p.
func (s Set) Has(p Permission) bool {
	return s.all || s.has[p]
}

// NewSet returns a Set of ps.
func NewSet(ps ...Permission) Set {
	var s Set
	s.add(ps, nil)
	return s
}

// HasAll reports whether s holds every one of ps; true for none.
func (s Set) HasAll(ps ...Permission) bool {
	return !slices.ContainsFunc(ps, func(p Permission) bool { return !s.Has(p) })
}

// HasAny reports whether s holds any of ps; false for none.
func (s Set) HasAny(ps ...Permission) bool {
	return slices.ContainsFunc(ps, s.Has)
}

// MayChange reports whether a holder of s, the User user, may change
// something createdBy made, given the "own" and "any" Permissions that
// guard it: any, or own for what they made themselves. Something nobody
// is recorded as having made (0) needs any.
func (s Set) MayChange(own, anyOf Permission, createdBy, user int64) bool {
	return s.Has(anyOf) || (s.Has(own) && createdBy != 0 && createdBy == user)
}

// add puts perms into s, keeping only those keep allows (all for nil).
func (s *Set) add(perms []Permission, keep func(Permission) bool) {
	for _, p := range perms {
		if keep != nil && !keep(p) {
			continue
		}
		if s.has == nil {
			s.has = map[Permission]bool{}
		}
		s.has[p] = true
	}
}

// List returns the Permissions in s, in catalogue order.
func (s Set) List() []Permission {
	out := []Permission{}
	for _, p := range catalogue {
		if s.Has(p) {
			out = append(out, p)
		}
	}
	return out
}
