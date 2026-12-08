package store

import (
	"context"
	"database/sql"
	"errors"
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
	Parent    int64
	CreatedAt time.Time
}

// Folders returns every folder, by name.
func (s *Store) Folders(ctx context.Context) ([]Folder, error) {
	return s.queryFolders(ctx, ` ORDER BY name COLLATE NOCASE, id`)
}

// queryFolders returns the folders that rest, appended to a SELECT from
// folders, selects.
func (s *Store) queryFolders(ctx context.Context, rest string, args ...any) ([]Folder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, ifnull(parent_id, 0), created_at FROM folders`+rest, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Folder{}
	for rows.Next() {
		var f Folder
		var created int64
		if err := rows.Scan(&f.ID, &f.Name, &f.Parent, &created); err != nil {
			return nil, err
		}
		f.CreatedAt = time.Unix(created, 0)
		out = append(out, f)
	}
	return out, rows.Err()
}

// Folder returns the folder with that ID.
func (s *Store) Folder(ctx context.Context, id int64) (Folder, error) {
	var f Folder
	var created int64
	err := s.db.QueryRowContext(ctx, `SELECT id, name, ifnull(parent_id, 0), created_at FROM folders WHERE id = ?`, id).
		Scan(&f.ID, &f.Name, &f.Parent, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Folder{}, ErrNotFound
	}
	f.CreatedAt = time.Unix(created, 0)
	return f, err
}

// CreateFolder adds a folder in parent, or at the top for 0. A parent that
// doesn't exist is ErrNotFound.
func (s *Store) CreateFolder(ctx context.Context, name string, parent int64, now time.Time) (Folder, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO folders (name, parent_id, created_at) VALUES (?, ?, ?)`,
		name, nullID(parent), now.Unix())
	if err != nil {
		return Folder{}, folderErr(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Folder{}, err
	}
	if err := s.reindexFolder(ctx, id); err != nil {
		return Folder{}, err
	}
	return Folder{ID: id, Name: name, Parent: parent, CreatedAt: time.Unix(now.Unix(), 0)}, nil
}

// RenameFolder renames a folder.
func (s *Store) RenameFolder(ctx context.Context, id int64, name string) error {
	if err := folderErr(one(s.db.ExecContext(ctx, `UPDATE folders SET name = ? WHERE id = ?`, name, id))); err != nil {
		return err
	}
	return s.reindexFolder(ctx, id)
}

// MoveFolder moves a folder into parent, or to the top for 0. Moving it
// into itself or one of its subfolders is ErrFolderCycle.
func (s *Store) MoveFolder(ctx context.Context, id, parent int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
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
}

// DeleteFolder deletes an empty folder; one with Tracks or folders in it
// is ErrFolderNotEmpty.
func (s *Store) DeleteFolder(ctx context.Context, id int64) error {
	err := one(s.db.ExecContext(ctx, `DELETE FROM folders WHERE id = ?`, id))
	if isForeignKey(err) {
		return ErrFolderNotEmpty
	}
	if err != nil {
		return err
	}
	return s.reindexFolder(ctx, id)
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
