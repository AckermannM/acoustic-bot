package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"
)

// ErrFolderNameTaken is a folder name already used beside it, ignoring
// case.
var ErrFolderNameTaken = errors.New("store: a folder beside it has that name")

// ErrFolderCycle is a move of a folder into itself or one of its
// subfolders.
var ErrFolderCycle = errors.New("store: a folder can't be moved into itself")

// ErrFolderNotEmpty is a delete of a folder that holds Tracks or folders.
var ErrFolderNotEmpty = errors.New("store: the folder isn't empty")

// Folder organises the Library into a tree.
type Folder struct {
	ID   int64
	Name string
	// Parent is the folder it is in, 0 at the top of the Library.
	Parent int64
	// CreatedBy is the User who created it, 0 if that User is gone or it
	// predates creators, and CreatedByName their username.
	CreatedBy     int64
	CreatedByName string
	CreatedAt     time.Time
}

// folderColumns and folderFrom select folders with their creator's
// username, as scanFolder reads them; f is the folder.
const (
	folderColumns = `f.id, f.name, ifnull(f.parent_id, 0), ifnull(f.created_by, 0), ifnull(u.username, ''), f.created_at`
	folderFrom    = ` FROM folders f LEFT JOIN users u ON u.id = f.created_by`
	selectFolders = `SELECT ` + folderColumns + folderFrom
)

// scanFolder reads a folder selected with folderColumns, and then extra.
func scanFolder(row interface{ Scan(...any) error }, extra ...any) (Folder, error) {
	var f Folder
	var created int64
	err := row.Scan(append([]any{&f.ID, &f.Name, &f.Parent, &f.CreatedBy, &f.CreatedByName, &created}, extra...)...)
	f.CreatedAt = time.Unix(created, 0)
	return f, err
}

// Folders returns every folder, by name.
func (s *Store) Folders(ctx context.Context) ([]Folder, error) {
	return s.queryFolders(ctx, ` ORDER BY f.name COLLATE NOCASE, f.id`)
}

// queryFolders returns the folders selectFolders+rest selects.
func (s *Store) queryFolders(ctx context.Context, rest string, args ...any) ([]Folder, error) {
	rows, err := s.db.QueryContext(ctx, selectFolders+rest, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Folder{}
	for rows.Next() {
		f, err := scanFolder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// Folder returns the folder with that ID.
func (s *Store) Folder(ctx context.Context, id int64) (Folder, error) {
	return folderIn(ctx, s.db, id)
}

// folderIn returns the folder with that ID, read through q.
func folderIn(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, id int64) (Folder, error) {
	f, err := scanFolder(q.QueryRowContext(ctx, selectFolders+` WHERE f.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Folder{}, ErrNotFound
	}
	return f, err
}

// FolderNamed returns the folder in parent, or at the top for 0, with that
// name ignoring case, as sibling names are unique; ErrNotFound if there is
// none.
func (s *Store) FolderNamed(ctx context.Context, parent int64, name string) (Folder, error) {
	f, err := scanFolder(s.db.QueryRowContext(ctx, selectFolders+` WHERE ifnull(f.parent_id, 0) = ? AND f.name = ? COLLATE NOCASE`,
		parent, name))
	if errors.Is(err, sql.ErrNoRows) {
		return Folder{}, ErrNotFound
	}
	return f, err
}

// CreateFolder adds a folder in parent, or at the top for 0, created by
// the User by. A parent or User that doesn't exist is ErrNotFound.
func (s *Store) CreateFolder(ctx context.Context, name string, parent, by int64, now time.Time) (Folder, error) {
	var f Folder
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO folders (name, parent_id, created_by, created_at) VALUES (?, ?, ?, ?)`,
			name, nullID(parent), nullID(by), now.Unix())
		if err != nil {
			return folderErr(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		f, err = folderIn(ctx, tx, id)
		return err
	})
	if err != nil {
		return Folder{}, err
	}
	if err := s.reindexFolder(ctx, f.ID); err != nil {
		return Folder{}, err
	}
	s.libraryChanged(parent)
	return f, nil
}

// RenameFolder renames a folder.
func (s *Store) RenameFolder(ctx context.Context, id int64, name string) error {
	var parent int64
	err := s.db.QueryRowContext(ctx, `UPDATE folders SET name = ? WHERE id = ? RETURNING ifnull(parent_id, 0)`, name, id).
		Scan(&parent)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return folderErr(err)
	}
	if err := s.reindexFolder(ctx, id); err != nil {
		return err
	}
	s.libraryChanged(parent, id)
	return nil
}

// MoveFolder moves a folder into parent, or to the top for 0. Moving it
// into itself or one of its subfolders is ErrFolderCycle.
func (s *Store) MoveFolder(ctx context.Context, id, parent int64) error {
	var from int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT ifnull(parent_id, 0) FROM folders WHERE id = ?`, id).Scan(&from)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// Walk up from the new parent: the folder mustn't be on the way.
		for p := parent; p != 0; {
			if p == id {
				return ErrFolderCycle
			}
			err := tx.QueryRowContext(ctx, `SELECT ifnull(parent_id, 0) FROM folders WHERE id = ?`, p).Scan(&p)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		return folderErr(one(tx.ExecContext(ctx, `UPDATE folders SET parent_id = ? WHERE id = ?`, nullID(parent), id)))
	})
	if err != nil {
		return err
	}
	s.libraryChanged(from, parent, id)
	return nil
}

// DeleteFolder deletes an empty folder; one with Tracks or folders in it
// is ErrFolderNotEmpty.
func (s *Store) DeleteFolder(ctx context.Context, id int64) error {
	var parent int64
	err := s.db.QueryRowContext(ctx, `DELETE FROM folders WHERE id = ? RETURNING ifnull(parent_id, 0)`, id).Scan(&parent)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if isForeignKey(err) {
		return ErrFolderNotEmpty
	}
	if err != nil {
		return err
	}
	if err := s.reindexFolder(ctx, id); err != nil {
		return err
	}
	s.libraryChanged(parent, id)
	return nil
}

// folderErr turns constraint violations into the store's errors: a name
// taken beside it, or a parent that doesn't exist.
func folderErr(err error) error {
	if isUnique(err) {
		return ErrFolderNameTaken
	}
	return fkErr(err)
}

// nullID is id for the database, NULL for 0.
func nullID(id int64) sql.NullInt64 {
	return sql.NullInt64{Int64: id, Valid: id != 0}
}

// Subfolder is a folder as its parent lists it: with the total length of
// every Track inside it, its subfolders' included.
type Subfolder struct {
	Folder
	Duration time.Duration
}

// FolderContents is a folder with the folders it is in and what it holds:
// its subfolders and its Tracks, in no particular order.
type FolderContents struct {
	// Folder is the folder, with ID 0 at the top of the Library.
	Folder Folder
	// Ancestors are the folders it is in, from the top down.
	Ancestors []Folder
	Folders   []Subfolder
	Tracks    []Track
}

// FolderContents returns the subfolders and Tracks in a folder, or at the
// top of the Library for 0. A folder that doesn't exist is ErrNotFound.
func (s *Store) FolderContents(ctx context.Context, id int64) (FolderContents, error) {
	var out FolderContents
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		out.Ancestors = []Folder{}
		if id != 0 {
			f, err := folderIn(ctx, tx, id)
			if err != nil {
				return err
			}
			out.Folder = f
			for p := f.Parent; p != 0; {
				a, err := folderIn(ctx, tx, p)
				if err != nil {
					return err
				}
				out.Ancestors = append(out.Ancestors, a)
				p = a.Parent
			}
			slices.Reverse(out.Ancestors)
		}
		// tree pairs each subfolder with itself and every folder inside it.
		rows, err := tx.QueryContext(ctx, `
			WITH RECURSIVE tree(root, id) AS (
				SELECT id, id FROM folders WHERE parent_id IS ?
				UNION ALL
				SELECT tree.root, f.id FROM folders f JOIN tree ON f.parent_id = tree.id
			)
			SELECT `+folderColumns+`,
				(SELECT ifnull(sum(t.duration_ms), 0) FROM tree JOIN tracks t ON t.folder_id = tree.id
					WHERE tree.root = f.id)
			`+folderFrom+` WHERE f.parent_id IS ?`, nullID(id), nullID(id))
		if err != nil {
			return err
		}
		defer rows.Close()
		out.Folders = []Subfolder{}
		for rows.Next() {
			var durationMs int64
			f, err := scanFolder(rows, &durationMs)
			if err != nil {
				return err
			}
			out.Folders = append(out.Folders, Subfolder{f, time.Duration(durationMs) * time.Millisecond})
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out.Tracks, err = queryTracks(ctx, tx, ` WHERE t.folder_id IS ?`, nullID(id))
		return err
	})
	return out, err
}
