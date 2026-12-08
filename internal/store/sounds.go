package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Sound is a short clip for the soundboard, played over the music. Only
// stored so far: the SinusBot importer brings SFX Tracks in as Sounds, and
// they become playable with the soundboard (PRD 5.1).
type Sound struct {
	ID   int64
	Name string
	// Blob is the SHA-256 of its audio, its name in the blob store, which
	// Tracks may share.
	Blob     string
	Duration time.Duration
	// Volume is its own volume in percent, 1 to 100; 0 plays it at the
	// default.
	Volume int
	// AddedBy is the User who added it, 0 if that User is gone, and
	// AddedByName their username.
	AddedBy     int64
	AddedByName string
	CreatedAt   time.Time
}

const selectSounds = `SELECT s.id, s.name, s.blob, s.duration_ms, ifnull(s.volume, 0), ifnull(s.added_by, 0),
	ifnull(u.username, ''), s.created_at
	FROM sounds s LEFT JOIN users u ON u.id = s.added_by`

func scanSound(row interface{ Scan(...any) error }) (Sound, error) {
	var s Sound
	var ms, created int64
	err := row.Scan(&s.ID, &s.Name, &s.Blob, &ms, &s.Volume, &s.AddedBy, &s.AddedByName, &created)
	s.Duration, s.CreatedAt = time.Duration(ms)*time.Millisecond, time.Unix(created, 0)
	return s, err
}

// Sounds returns every Sound, by name.
func (s *Store) Sounds(ctx context.Context) ([]Sound, error) {
	rows, err := s.db.QueryContext(ctx, selectSounds+` ORDER BY s.name COLLATE NOCASE, s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Sound{}
	for rows.Next() {
		so, err := scanSound(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, so)
	}
	return out, rows.Err()
}

// Sound returns the Sound with that ID.
func (s *Store) Sound(ctx context.Context, id int64) (Sound, error) {
	so, err := scanSound(s.db.QueryRowContext(ctx, selectSounds+` WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Sound{}, ErrNotFound
	}
	return so, err
}
