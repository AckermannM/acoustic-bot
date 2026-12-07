// Package access holds the Permission catalogue and decides which
// Permissions a User holds.
//
// Permissions come from Roles handed out through Grants (PRD section 2);
// an Owner holds every Permission regardless of Grants. Grants arrive with
// "Users, Roles and Grants" (#28); until then a User who isn't an Owner
// holds none.
package access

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

	PlaybackControl Permission = "playback.control" // ⓘ
	QueueAdd        Permission = "queue.add"        // ⓘ
	QueueAddFront   Permission = "queue.add_front"  // ⓘ
	QueueManageOwn  Permission = "queue.manage.own" // ⓘ
	QueueManageAny  Permission = "queue.manage.any" // ⓘ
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
	PlaybackControl, QueueAdd, QueueAddFront, QueueManageOwn, QueueManageAny, PlaySound,
	ManageSounds,
	InstanceConnect, InstanceSettings,
	ManageInstances, ManageUsers, ManageRoles, EditHostSettings, PairEgress,
	AuthoriseCompanion,
}

// Catalogue returns every Permission, in the PRD's order.
func Catalogue() []Permission {
	return append([]Permission(nil), catalogue...)
}

// Principal is who is asking.
type Principal struct {
	UserID int64
	Owner  bool
}

// Set is a set of Permissions.
type Set struct {
	all   bool
	perms map[Permission]bool
}

// Has reports whether s holds p.
func (s Set) Has(p Permission) bool {
	return s.all || s.perms[p]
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

// Effective returns the Permissions p holds on the Host.
func Effective(p Principal) Set {
	if p.Owner {
		return Set{all: true}
	}
	return Set{}
}
