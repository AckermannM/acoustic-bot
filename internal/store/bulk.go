package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// Items names folders, Tracks and Stations by ID, for an operation on
// several at once.
type Items struct {
	Folders  []int64
	Tracks   []int64
	Stations []int64
}

// Moved is an item a bulk move moved, with the folder it was in, 0 at the
// top of the Library.
type Moved struct {
	ID   int64
	From int64
}

// MovedItems are the folders, Tracks and Stations a bulk move moved, as
// listed.
type MovedItems struct {
	Folders  []Moved
	Tracks   []Moved
	Stations []Moved
}

// MoveItems moves folders, Tracks and Stations into target, or to the top of the
// Library for 0, all or nothing. An item inside a listed folder stays
// where it is, inside it. Moving a folder into itself or one of its
// subfolders is ErrFolderCycle, a name taken in target
// ErrFolderNameTaken, and a folder, Track, Station or target that doesn't
// exist ErrNotFound.
func (s *Store) MoveItems(ctx context.Context, items Items, target int64) (MovedItems, error) {
	out := MovedItems{Folders: []Moved{}, Tracks: []Moved{}, Stations: []Moved{}}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		parents, listed, err := listedFolders(ctx, tx, items.Folders)
		if err != nil {
			return err
		}
		if target != 0 {
			if _, ok := parents[target]; !ok {
				return ErrNotFound
			}
			if within(parents, listed, target) {
				return ErrFolderCycle
			}
		}
		for _, id := range items.Folders {
			from := parents[id]
			if within(parents, listed, from) || movedHas(out.Folders, id) {
				continue
			}
			if err := folderErr(one(tx.ExecContext(ctx, `UPDATE folders SET parent_id = ? WHERE id = ?`, nullID(target), id))); err != nil {
				return err
			}
			out.Folders = append(out.Folders, Moved{id, from})
		}
		for _, kind := range []struct {
			table string
			ids   []int64
			moved *[]Moved
		}{
			{"tracks", items.Tracks, &out.Tracks},
			{"stations", items.Stations, &out.Stations},
		} {
			for _, id := range kind.ids {
				var from int64
				err := tx.QueryRowContext(ctx, `SELECT ifnull(folder_id, 0) FROM `+kind.table+` WHERE id = ?`, id).Scan(&from)
				if errors.Is(err, sql.ErrNoRows) {
					return ErrNotFound
				}
				if err != nil {
					return err
				}
				if within(parents, listed, from) || movedHas(*kind.moved, id) {
					continue
				}
				if _, err := tx.ExecContext(ctx, `UPDATE `+kind.table+` SET folder_id = ? WHERE id = ?`, nullID(target), id); err != nil {
					return err
				}
				*kind.moved = append(*kind.moved, Moved{id, from})
			}
		}
		return nil
	})
	if err != nil {
		return MovedItems{}, err
	}
	// A moved folder's own ID names it too: its path shows below it.
	changed := []int64{target}
	for _, m := range out.Folders {
		changed = append(changed, m.From, m.ID)
	}
	for _, m := range slices.Concat(out.Tracks, out.Stations) {
		changed = append(changed, m.From)
	}
	s.libraryChanged(changed...)
	return out, nil
}

// movedHas reports whether ms already holds the item with that ID: the
// item was listed twice.
func movedHas(ms []Moved, id int64) bool {
	return slices.ContainsFunc(ms, func(m Moved) bool { return m.ID == id })
}

// Deletion is what a bulk delete takes away.
type Deletion struct {
	// Names are the names of the folders, then the titles of the Tracks,
	// then the names of the Stations, that were listed, in the order
	// listed, without those inside a listed folder.
	Names []string
	// Folders are the IDs of every folder deleted: the listed ones and
	// every folder inside them.
	Folders []int64
	// Tracks are every Track deleted: the listed ones and every Track in
	// a deleted folder.
	Tracks []Track
	// Stations are every Station deleted: the listed ones and every
	// Station in a deleted folder.
	Stations []Station
	// UnusedBlobs are the blobs of deleted Tracks that no Track uses any
	// more, known only once the delete is done.
	UnusedBlobs []string

	// changed are the folders whose contents the delete changes: each
	// deleted folder, the one it was in, and each deleted Track's and
	// Station's.
	changed []int64
}

// DeleteItems deletes folders, with everything inside them, Tracks and
// Stations, all or nothing. A Track's Playlist entries go with it. Before
// anything changes, allow sees what would go: when it returns an error,
// nothing changes and DeleteItems returns that error along with what
// allow saw, so a dry run is an allow that always refuses. A folder, Track
// or Station that doesn't exist is ErrNotFound.
func (s *Store) DeleteItems(ctx context.Context, items Items, allow func(Deletion) error) (Deletion, error) {
	var d Deletion
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		d, err = deletionIn(ctx, tx, items)
		if err != nil {
			return err
		}
		if err := allow(d); err != nil {
			return err
		}
		ids := make([]int64, 0, len(d.Tracks))
		blobs := map[string]bool{}
		for _, t := range d.Tracks {
			ids = append(ids, t.ID)
			blobs[t.Blob] = true
		}
		if len(ids) > 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM tracks WHERE id IN (`+placeholders(len(ids))+`)`, anys(ids)...); err != nil {
				return err
			}
		}
		for _, st := range d.Stations {
			if _, err := tx.ExecContext(ctx, `DELETE FROM stations WHERE id = ?`, st.ID); err != nil {
				return err
			}
		}
		// d.Folders lists every folder after the folders inside it.
		for _, id := range d.Folders {
			if _, err := tx.ExecContext(ctx, `DELETE FROM folders WHERE id = ?`, id); err != nil {
				return err
			}
		}
		for b := range blobs {
			var used bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tracks WHERE blob = ?1) OR EXISTS (SELECT 1 FROM sounds WHERE blob = ?1)`, b).Scan(&used); err != nil {
				return err
			}
			if !used {
				d.UnusedBlobs = append(d.UnusedBlobs, b)
			}
		}
		return nil
	})
	if err != nil {
		return d, err
	}
	for _, t := range d.Tracks {
		if err := s.reindexTrack(ctx, t.ID); err != nil {
			return d, err
		}
	}
	for _, id := range d.Folders {
		if err := s.reindexFolder(ctx, id); err != nil {
			return d, err
		}
	}
	s.libraryChanged(d.changed...)
	return d, nil
}

// deletionIn works out, in tx, what deleting the folders, Tracks and
// Stations takes away; its folders come deepest first.
func deletionIn(ctx context.Context, tx *sql.Tx, items Items) (Deletion, error) {
	d := Deletion{Names: []string{}, Folders: []int64{}, Tracks: []Track{}, Stations: []Station{}}
	parents, listed, err := listedFolders(ctx, tx, items.Folders)
	if err != nil {
		return d, err
	}
	named := map[int64]bool{}
	for _, id := range items.Folders {
		if named[id] || within(parents, listed, parents[id]) {
			continue
		}
		named[id] = true
		f, err := folderIn(ctx, tx, id)
		if err != nil {
			return d, err
		}
		d.Names = append(d.Names, f.Name)
	}

	depth := map[int64]int{}
	for id := range parents {
		if !within(parents, listed, id) {
			continue
		}
		d.Folders = append(d.Folders, id)
		d.changed = append(d.changed, id, parents[id])
		for f := id; f != 0; f = parents[f] {
			depth[id]++
		}
	}
	slices.SortFunc(d.Folders, func(a, b int64) int { return depth[b] - depth[a] })

	seen := map[int64]bool{}
	if len(d.Folders) > 0 {
		inside, err := queryTracks(ctx, tx, ` WHERE t.folder_id IN (`+placeholders(len(d.Folders))+`) ORDER BY t.id`, anys(d.Folders)...)
		if err != nil {
			return d, err
		}
		for _, t := range inside {
			seen[t.ID] = true
			d.Tracks = append(d.Tracks, t)
		}
	}
	for _, id := range items.Tracks {
		t, err := scanTrack(tx.QueryRowContext(ctx, selectTracks+` WHERE t.id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return d, ErrNotFound
		}
		if err != nil {
			return d, err
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		d.Names = append(d.Names, t.Title)
		d.Tracks = append(d.Tracks, t)
	}
	if err := stationDeletionIn(ctx, tx, items.Stations, &d); err != nil {
		return d, err
	}
	for _, t := range d.Tracks {
		d.changed = append(d.changed, t.Folder)
	}
	for _, st := range d.Stations {
		d.changed = append(d.changed, st.Folder)
	}
	return d, nil
}

// stationDeletionIn adds to d, in tx, the Stations in its folders and
// those listed.
func stationDeletionIn(ctx context.Context, tx *sql.Tx, listed []int64, d *Deletion) error {
	seen := map[int64]bool{}
	if len(d.Folders) > 0 {
		inside, err := queryStations(ctx, tx, ` WHERE s.folder_id IN (`+placeholders(len(d.Folders))+`) ORDER BY s.id`, anys(d.Folders)...)
		if err != nil {
			return err
		}
		for _, st := range inside {
			seen[st.ID] = true
			d.Stations = append(d.Stations, st)
		}
	}
	for _, id := range listed {
		st, err := scanStation(tx.QueryRowContext(ctx, selectStations+` WHERE s.id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		d.Names = append(d.Names, st.Name)
		d.Stations = append(d.Stations, st)
	}
	return nil
}

// folderParents maps every folder to its parent, 0 at the top.
func folderParents(ctx context.Context, q queryer) (map[int64]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, ifnull(parent_id, 0) FROM folders`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, parent int64
		if err := rows.Scan(&id, &parent); err != nil {
			return nil, err
		}
		out[id] = parent
	}
	return out, rows.Err()
}

// listedFolders maps every folder to its parent, 0 at the top, and sets
// out the listed folders; a listed folder that doesn't exist is
// ErrNotFound.
func listedFolders(ctx context.Context, q queryer, folders []int64) (parents map[int64]int64, listed map[int64]bool, err error) {
	parents, err = folderParents(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	listed = map[int64]bool{}
	for _, id := range folders {
		if _, ok := parents[id]; !ok {
			return nil, nil, ErrNotFound
		}
		listed[id] = true
	}
	return parents, listed, nil
}

// within reports whether folder or a folder it is in is one of listed.
// Folder 0 is the top, within nothing.
func within(parents map[int64]int64, listed map[int64]bool, folder int64) bool {
	for f := folder; f != 0; f = parents[f] {
		if listed[f] {
			return true
		}
	}
	return false
}
