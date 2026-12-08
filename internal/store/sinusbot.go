package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/activity"
)

// SinusBotFolder is a SinusBot folder to import.
type SinusBotFolder struct {
	// ID is its SinusBot id, Parent its parent's, "" at the top.
	ID, Parent string
	Name       string
}

// SinusBotTrack is a SinusBot Track to import, its blob already in the
// blob store.
type SinusBotTrack struct {
	// ID is its SinusBot id, Parent its folder's, "" at the top.
	ID, Parent string
	Blob       string
	Meta       TrackMeta
	// PlayCount is SinusBot's play count.
	PlayCount int64
}

// SinusBotImport is one run of the SinusBot importer.
type SinusBotImport struct {
	// Owner is the Owner running it, who owns what it adds.
	Owner int64
	// Folders come parents first.
	Folders []SinusBotFolder
	Tracks  []SinusBotTrack
	Now     time.Time
	// DryRun works out every outcome and then changes nothing.
	DryRun bool
}

// ImportAction is what an import did with one SinusBot item.
type ImportAction string

const (
	// ImportAdded is an item imported for the first time.
	ImportAdded ImportAction = "added"
	// ImportUpdated is an item imported before and changed in SinusBot
	// since, updated as nobody edited it in acoustic-bot.
	ImportUpdated ImportAction = "updated"
	// ImportUnchanged is an item imported before that changed on neither
	// side.
	ImportUnchanged ImportAction = "unchanged"
	// ImportKeptEdited is an item edited in acoustic-bot since it was
	// last imported, which the import leaves as it is.
	ImportKeptEdited ImportAction = "kept"
	// ImportKeptDeleted is an item deleted in acoustic-bot since it was
	// last imported, which the import doesn't bring back.
	ImportKeptDeleted ImportAction = "deleted"
)

// SinusBotOutcome is what an import did with one SinusBot item.
type SinusBotOutcome struct {
	// Kind is "folder" or "track".
	Kind string
	// SinusBotID is the item's SinusBot id; ID its acoustic-bot id, 0
	// after a dry run or for a deleted item.
	SinusBotID string
	ID         int64
	Action     ImportAction
	// Name is the folder's name or the Track's title in acoustic-bot.
	Name string
	// Note explains anything unexpected, such as a renamed folder.
	Note string
}

// errDryRun rolls a dry run's transaction back.
var errDryRun = errors.New("store: dry run")

// folderWritten and trackWritten are what an import writes into an item,
// kept to tell later whether someone edited it.
type folderWritten struct {
	Name   string `json:"name"`
	Parent int64  `json:"parent"`
}

type trackWritten struct {
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
	Folder int64  `json:"folder"`
}

// ImportSinusBot imports folders and Tracks from SinusBot, all or nothing.
// An item imported before is updated if nobody edited it in acoustic-bot
// since; nothing is deleted. A folder name taken beside it gets a number.
func (s *Store) ImportSinusBot(ctx context.Context, in SinusBotImport) ([]SinusBotOutcome, error) {
	var out []SinusBotOutcome
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		im := &importer{tx: tx, in: in, folders: map[string]int64{}}
		if err := tx.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, in.Owner).Scan(&im.owner); err != nil {
			return fmt.Errorf("the importing Owner: %w", err)
		}
		for _, f := range in.Folders {
			o, err := im.folder(ctx, f)
			if err == nil {
				err = im.log(ctx, o, activity.FolderImported, activity.FolderReimported, o.Name)
			}
			if err != nil {
				return fmt.Errorf("folder %s: %w", f.ID, err)
			}
			out = append(out, o)
		}
		for _, t := range in.Tracks {
			o, err := im.track(ctx, t)
			if err == nil {
				name := o.Name
				if t.Meta.Artist != "" {
					name = t.Meta.Artist + " – " + name
				}
				err = im.log(ctx, o, activity.TrackImported, activity.TrackReimported, name)
			}
			if err != nil {
				return fmt.Errorf("Track %s: %w", t.ID, err)
			}
			out = append(out, o)
		}
		if in.DryRun {
			return errDryRun
		}
		return nil
	})
	if in.DryRun && errors.Is(err, errDryRun) {
		for i := range out {
			out[i].ID = 0
		}
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.loadIndex(ctx); err != nil {
		return nil, err
	}
	s.libraryChanged(0)
	return out, nil
}

// importer runs one ImportSinusBot in its transaction.
type importer struct {
	tx *sql.Tx
	in SinusBotImport
	// folders maps the SinusBot ids of the folders seen so far to
	// acoustic-bot's, 0 for one that is gone.
	folders map[string]int64
	// owner is the importing Owner's username, for the activity log.
	owner string
}

// log notes an added or updated item in the activity log, as the
// importing Owner's doing: the item's "imported from SinusBot" history.
func (im *importer) log(ctx context.Context, o SinusBotOutcome, added, updated activity.Action, subject string) error {
	action := added
	switch o.Action {
	case ImportAdded:
	case ImportUpdated:
		action = updated
	default:
		return nil
	}
	_, err := im.tx.ExecContext(ctx, `INSERT INTO activity (at, user_id, actor, action, subject, instance)
		VALUES (?, ?, ?, ?, ?, '')`, im.in.Now.Unix(), nullID(im.in.Owner), im.owner, string(action), subject)
	return err
}

// mapping is an item's row in sinusbot_imports.
type mapping struct {
	id        sql.NullInt64
	written   string
	playCount int64
}

func (im *importer) mapping(ctx context.Context, kind, id string) (mapping, bool, error) {
	var m mapping
	err := im.tx.QueryRowContext(ctx, `SELECT CASE kind WHEN 'folder' THEN folder_id ELSE track_id END,
		written, play_count FROM sinusbot_imports WHERE kind = ? AND sinusbot_id = ?`, kind, id).
		Scan(&m.id, &m.written, &m.playCount)
	if errors.Is(err, sql.ErrNoRows) {
		return mapping{}, false, nil
	}
	return m, err == nil, err
}

func (im *importer) setMapping(ctx context.Context, kind, sinusID string, id int64, written any, plays int64) error {
	js, err := json.Marshal(written)
	if err != nil {
		return err
	}
	var folder, track sql.NullInt64
	if kind == "folder" {
		folder = nullID(id)
	} else {
		track = nullID(id)
	}
	now := im.in.Now.Unix()
	_, err = im.tx.ExecContext(ctx, `
		INSERT INTO sinusbot_imports (kind, sinusbot_id, folder_id, track_id, written, play_count, imported_by, imported_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (kind, sinusbot_id) DO UPDATE SET written = excluded.written, play_count = excluded.play_count,
			updated_at = excluded.updated_at`,
		kind, sinusID, folder, track, string(js), plays, nullID(im.in.Owner), now, now)
	return err
}

// parent returns the acoustic-bot folder for a SinusBot parent id, and a
// note if it can't be the one SinusBot has.
func (im *importer) parent(id string) (int64, string) {
	if id == "" {
		return 0, ""
	}
	f, ok := im.folders[id]
	switch {
	case !ok:
		return 0, "its SinusBot folder wasn't imported, so it is at the top of the Library"
	case f == 0:
		return 0, "its folder was deleted in acoustic-bot, so it is at the top of the Library"
	}
	return f, ""
}

func (im *importer) folder(ctx context.Context, f SinusBotFolder) (SinusBotOutcome, error) {
	o := SinusBotOutcome{Kind: "folder", SinusBotID: f.ID}
	parent, note := im.parent(f.Parent)
	m, found, err := im.mapping(ctx, "folder", f.ID)
	if err != nil {
		return o, err
	}
	if found && !m.id.Valid {
		im.folders[f.ID] = 0
		o.Action, o.Name = ImportKeptDeleted, f.Name
		return o, nil
	}
	if !found {
		name, id, err := im.insertFolder(ctx, f.Name, parent)
		if err != nil {
			return o, err
		}
		im.folders[f.ID] = id
		o.ID, o.Name, o.Action = id, name, ImportAdded
		o.Note = joinNotes(note, renamed(f.Name, name))
		return o, im.setMapping(ctx, "folder", f.ID, id, folderWritten{name, parent}, 0)
	}
	id := m.id.Int64
	im.folders[f.ID] = id
	cur, err := folderIn(ctx, im.tx, id)
	if err != nil {
		return o, err
	}
	o.ID, o.Name = id, cur.Name
	var was folderWritten
	if err := json.Unmarshal([]byte(m.written), &was); err != nil {
		return o, err
	}
	if was != (folderWritten{cur.Name, cur.Parent}) {
		o.Action = ImportKeptEdited
		return o, nil
	}
	if cur.Parent != parent {
		inside, err := im.within(ctx, parent, id)
		if err != nil {
			return o, err
		}
		if inside {
			// Its new SinusBot parent is inside it here, kept there by an
			// edit in acoustic-bot.
			parent = cur.Parent
			note = joinNotes(note, "SinusBot moved it into a folder that is inside it here, so it stays where it is")
		}
	}
	name, err := im.updateFolder(ctx, id, f.Name, parent, cur)
	if err != nil {
		return o, err
	}
	o.Action, o.Name, o.Note = ImportUpdated, name, joinNotes(note, renamed(f.Name, name))
	if name == cur.Name && parent == cur.Parent {
		o.Action = ImportUnchanged
	}
	return o, im.setMapping(ctx, "folder", f.ID, id, folderWritten{name, parent}, 0)
}

// within reports whether folder is folder id or inside it.
func (im *importer) within(ctx context.Context, folder, id int64) (bool, error) {
	for folder != 0 {
		if folder == id {
			return true, nil
		}
		f, err := folderIn(ctx, im.tx, folder)
		if err != nil {
			return false, err
		}
		folder = f.Parent
	}
	return false, nil
}

// folderName returns the n-th name to try for a folder named name: name
// itself, then "name (2)", "name (3)" and so on.
func folderName(name string, n int) string {
	if name == "" {
		name = "Untitled folder"
	}
	if n == 1 {
		return name
	}
	return fmt.Sprintf("%s (%d)", name, n)
}

func (im *importer) insertFolder(ctx context.Context, name string, parent int64) (string, int64, error) {
	for n := 1; ; n++ {
		try := folderName(name, n)
		res, err := im.tx.ExecContext(ctx, `INSERT INTO folders (name, parent_id, created_by, created_at) VALUES (?, ?, ?, ?)`,
			try, nullID(parent), nullID(im.in.Owner), im.in.Now.Unix())
		if isUnique(err) {
			continue
		}
		if err != nil {
			return "", 0, err
		}
		id, err := res.LastInsertId()
		return try, id, err
	}
}

func (im *importer) updateFolder(ctx context.Context, id int64, name string, parent int64, cur Folder) (string, error) {
	for n := 1; ; n++ {
		try := folderName(name, n)
		if try == cur.Name && parent == cur.Parent {
			return try, nil
		}
		_, err := im.tx.ExecContext(ctx, `UPDATE folders SET name = ?, parent_id = ? WHERE id = ?`, try, nullID(parent), id)
		if isUnique(err) {
			continue
		}
		return try, err
	}
}

func (im *importer) track(ctx context.Context, t SinusBotTrack) (SinusBotOutcome, error) {
	o := SinusBotOutcome{Kind: "track", SinusBotID: t.ID, Name: t.Meta.Title}
	folder, note := im.parent(t.Parent)
	o.Note = note
	m, found, err := im.mapping(ctx, "track", t.ID)
	if err != nil {
		return o, err
	}
	if found && !m.id.Valid {
		o.Action, o.Note = ImportKeptDeleted, ""
		return o, nil
	}
	written := trackWritten{t.Meta.Title, t.Meta.Artist, t.Meta.Album, folder}
	if !found {
		res, err := im.tx.ExecContext(ctx, `
			INSERT INTO tracks (blob, folder_id, title, artist, album, duration_ms, has_cover, added_by, created_at, play_count)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.Blob, nullID(folder), t.Meta.Title, t.Meta.Artist, t.Meta.Album, t.Meta.Duration.Milliseconds(),
			t.Meta.HasCover, nullID(im.in.Owner), im.in.Now.Unix(), t.PlayCount)
		if err != nil {
			return o, err
		}
		if o.ID, err = res.LastInsertId(); err != nil {
			return o, err
		}
		o.Action = ImportAdded
		return o, im.setMapping(ctx, "track", t.ID, o.ID, written, t.PlayCount)
	}
	o.ID = m.id.Int64
	// Plays aren't edits: those since the last import count either way.
	if _, err := im.tx.ExecContext(ctx, `UPDATE tracks SET play_count = max(0, play_count + ?) WHERE id = ?`,
		t.PlayCount-m.playCount, o.ID); err != nil {
		return o, err
	}
	var cur trackWritten
	var folderID sql.NullInt64
	if err := im.tx.QueryRowContext(ctx, `SELECT title, artist, album, folder_id FROM tracks WHERE id = ?`, o.ID).
		Scan(&cur.Title, &cur.Artist, &cur.Album, &folderID); err != nil {
		return o, err
	}
	cur.Folder = folderID.Int64
	o.Name = cur.Title
	var was trackWritten
	if err := json.Unmarshal([]byte(m.written), &was); err != nil {
		return o, err
	}
	if was != cur {
		o.Action, o.Note = ImportKeptEdited, ""
		// The plays still count.
		return o, im.setMapping(ctx, "track", t.ID, o.ID, was, t.PlayCount)
	}
	o.Action, o.Name = ImportUnchanged, t.Meta.Title
	if written != cur {
		o.Action = ImportUpdated
		if _, err := im.tx.ExecContext(ctx, `UPDATE tracks SET title = ?, artist = ?, album = ?, folder_id = ? WHERE id = ?`,
			written.Title, written.Artist, written.Album, nullID(written.Folder), o.ID); err != nil {
			return o, err
		}
	}
	return o, im.setMapping(ctx, "track", t.ID, o.ID, written, t.PlayCount)
}

// SinusBotRecord is an item's record of having been imported from
// SinusBot.
type SinusBotRecord struct {
	SinusBotID string
	// ImportedBy is the Owner who first imported it, 0 if they are gone.
	ImportedBy int64
	ImportedAt time.Time
	// UpdatedAt is when an import last wrote it.
	UpdatedAt time.Time
}

// SinusBotImported returns how the folder or Track (kind "folder" or
// "track") with that ID was imported from SinusBot; ErrNotFound if it
// wasn't.
func (s *Store) SinusBotImported(ctx context.Context, kind string, id int64) (SinusBotRecord, error) {
	col := "track_id"
	if kind == "folder" {
		col = "folder_id"
	}
	var r SinusBotRecord
	var by sql.NullInt64
	var at, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT sinusbot_id, imported_by, imported_at, updated_at FROM sinusbot_imports
		WHERE kind = ? AND `+col+` = ?`, kind, id).Scan(&r.SinusBotID, &by, &at, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return SinusBotRecord{}, ErrNotFound
	}
	r.ImportedBy, r.ImportedAt, r.UpdatedAt = by.Int64, time.Unix(at, 0), time.Unix(updated, 0)
	return r, err
}

// renamed notes that a folder got another name than SinusBot's.
func renamed(want, got string) string {
	if want == got {
		return ""
	}
	return fmt.Sprintf("named %q, as %q was taken or empty", got, want)
}

func joinNotes(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "; " + b
}
