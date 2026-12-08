package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Station is a saved link to a live audio stream, such as internet radio,
// kept in the Library. It has no blob: it is never downloaded.
type Station struct {
	ID   int64
	Name string
	// URL is the stream's link.
	URL string
	// Folder is the folder it is in, 0 at the top of the Library.
	Folder int64
	// AddedBy is the User who added it, 0 if that User is gone, and
	// AddedByName their username.
	AddedBy     int64
	AddedByName string
	CreatedAt   time.Time
}

// selectStations selects Stations with their adder's username, as
// scanStation reads them; s is the Station.
const selectStations = `SELECT s.id, s.name, s.url, ifnull(s.folder_id, 0), ifnull(s.added_by, 0), ifnull(u.username, ''), s.created_at
	FROM stations s LEFT JOIN users u ON u.id = s.added_by`

func scanStation(row interface{ Scan(...any) error }) (Station, error) {
	var s Station
	var created int64
	err := row.Scan(&s.ID, &s.Name, &s.URL, &s.Folder, &s.AddedBy, &s.AddedByName, &created)
	s.CreatedAt = time.Unix(created, 0)
	return s, err
}

// queryStations returns the Stations selectStations+rest selects.
func queryStations(ctx context.Context, q queryer, rest string, args ...any) ([]Station, error) {
	rows, err := q.QueryContext(ctx, selectStations+rest, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Station{}
	for rows.Next() {
		s, err := scanStation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// CreateStation adds a Station named name for the stream at url, in
// folder, or at the top of the Library for 0. A folder or User that
// doesn't exist is ErrNotFound.
func (s *Store) CreateStation(ctx context.Context, name, url string, folder, addedBy int64, now time.Time) (Station, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO stations (name, url, folder_id, added_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		name, url, nullID(folder), nullID(addedBy), now.Unix())
	if err != nil {
		return Station{}, fkErr(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Station{}, err
	}
	s.libraryChanged(folder)
	return s.Station(ctx, id)
}

// Station returns the Station with that ID.
func (s *Store) Station(ctx context.Context, id int64) (Station, error) {
	st, err := scanStation(s.db.QueryRowContext(ctx, selectStations+` WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Station{}, ErrNotFound
	}
	return st, err
}

// Stations returns every Station, oldest first.
func (s *Store) Stations(ctx context.Context) ([]Station, error) {
	return queryStations(ctx, s.db, ` ORDER BY s.id`)
}

// SetStation changes a Station's name and link.
func (s *Store) SetStation(ctx context.Context, id int64, name, url string) error {
	var folder int64
	err := s.db.QueryRowContext(ctx, `UPDATE stations SET name = ?, url = ? WHERE id = ? RETURNING ifnull(folder_id, 0)`,
		name, url, id).Scan(&folder)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	s.libraryChanged(folder)
	return nil
}
