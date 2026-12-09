// Package activity names what goes into the activity log (PRD 4.9): who
// changed the Library, skipped or removed Queue items, changed Roles and
// Grants, paired, paused, removed or shared an Egress, turned a Feature
// switch on or off, added, edited or deleted Sounds, authorised or revoked
// a Companion App, or signed in.
// Users with manage Users read it in the web UI.
//
// To log something, build an Entry and hand it to Record with a Recorder,
// which the store is.
package activity

import (
	"context"
	"log/slog"
	"time"
)

// Action names what someone did. Its value is a stable name used in the
// API and the database.
type Action string

// The Actions the log records.
const (
	SignedIn Action = "session.signed_in"

	TrackAdded   Action = "track.added"
	TrackEdited  Action = "track.edited"
	TrackDeleted Action = "track.deleted"

	StationAdded   Action = "station.added"
	StationEdited  Action = "station.edited"
	StationDeleted Action = "station.deleted"

	SoundAdded   Action = "sound.added"
	SoundEdited  Action = "sound.edited"
	SoundDeleted Action = "sound.deleted"

	FolderCreated Action = "folder.created"
	FolderEdited  Action = "folder.edited"
	FolderDeleted Action = "folder.deleted"
	// ItemsMoved and ItemsDeleted are folders, Tracks and Stations moved or deleted
	// in one go.
	ItemsMoved   Action = "library.moved"
	ItemsDeleted Action = "library.deleted"

	// TrackImported and FolderImported are imported from SinusBot for
	// the first time; TrackReimported and FolderReimported are updated by
	// a later import.
	TrackImported    Action = "track.imported"
	TrackReimported  Action = "track.reimported"
	FolderImported   Action = "folder.imported"
	FolderReimported Action = "folder.reimported"
	// The same for Stations, Sounds and Playlists.
	StationImported    Action = "station.imported"
	StationReimported  Action = "station.reimported"
	SoundImported      Action = "sound.imported"
	SoundReimported    Action = "sound.reimported"
	PlaylistImported   Action = "playlist.imported"
	PlaylistReimported Action = "playlist.reimported"

	PlaylistCreated Action = "playlist.created"
	PlaylistEdited  Action = "playlist.edited"
	PlaylistDeleted Action = "playlist.deleted"

	QueueSkipped Action = "queue.skipped"
	QueueRemoved Action = "queue.removed"
	QueueCleared Action = "queue.cleared"

	RoleCreated  Action = "role.created"
	RoleEdited   Action = "role.edited"
	RoleDeleted  Action = "role.deleted"
	GrantCreated Action = "grant.created"
	GrantDeleted Action = "grant.deleted"
	OwnerMade    Action = "user.made_owner"
	OwnerUnmade  Action = "user.unmade_owner"

	EgressPaired  Action = "egress.paired"
	EgressPaused  Action = "egress.paused"
	EgressResumed Action = "egress.resumed"
	EgressRemoved Action = "egress.removed"
	// The share Actions' subject is "<Egress> with <username>".
	EgressShared      Action = "egress.shared"
	EgressShareEdited Action = "egress.share_edited"
	EgressUnshared    Action = "egress.unshared"

	// The Feature switch Actions' subject is the switch's name, such as
	// "password reset by email".
	FeatureTurnedOn  Action = "feature.turned_on"
	FeatureTurnedOff Action = "feature.turned_off"

	// The Companion App Actions' subject is the app's name.
	AppAuthorised Action = "app.authorised"
	AppRevoked    Action = "app.revoked"
)

// Entry is one thing someone did.
type Entry struct {
	ID int64
	At time.Time
	// UserID is the User who did it, or 0 for someone who isn't one, such
	// as a Guest in voice-server chat, and once the User is deleted.
	UserID int64
	// Actor names who did it, as they were called then: a username, or a
	// nickname in voice-server chat.
	Actor  string
	Action Action
	// Subject names what it was done to, such as a Track or a Role, if
	// anything.
	Subject string
	// Instance names the Instance it was done on, if any.
	Instance string
}

// Recorder keeps Entries in the log.
type Recorder interface {
	RecordActivity(ctx context.Context, e Entry) error
}

// Record adds e to the log through rec, at now if e has no time. What it
// logs has happened by then, so a failure to log it is only reported to
// log, and the caller's work isn't undone. It records even once ctx is
// cancelled.
func Record(ctx context.Context, rec Recorder, log *slog.Logger, e Entry) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	if err := rec.RecordActivity(context.WithoutCancel(ctx), e); err != nil {
		log.ErrorContext(ctx, "record activity", "action", e.Action, "user_id", e.UserID, "err", err)
	}
}

// Retention bounds: Entries are kept DefaultRetentionDays unless the
// Host's settings say otherwise, between MinRetentionDays and
// MaxRetentionDays.
const (
	DefaultRetentionDays = 30
	MinRetentionDays     = 1
	MaxRetentionDays     = 3650
)
