package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// TrackMeta is a Track's metadata.
type TrackMeta struct {
	Title    string
	Artist   string
	Album    string
	Duration time.Duration
}

// Track is one playable piece of music in the Library.
type Track struct {
	ID int64
	// Blob is the SHA-256 of the Track's audio, its name in the blob
	// store.
	Blob string
	TrackMeta
	// AddedBy is the User who added it, 0 if that User is gone.
	AddedBy   int64
	CreatedAt time.Time
	// PlayCount is how often it has started playing, on any Instance.
	PlayCount int64
}

const trackColumns = `id, blob, title, artist, album, duration_ms, added_by, created_at, play_count`

// CreateTrack adds a Track on the blob with that hash.
func (s *Store) CreateTrack(ctx context.Context, blob string, meta TrackMeta, addedBy int64, now time.Time) (Track, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO tracks (blob, title, artist, album, duration_ms, added_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		blob, meta.Title, meta.Artist, meta.Album, meta.Duration.Milliseconds(), addedBy, now.Unix())
	if err != nil {
		return Track{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Track{}, err
	}
	return Track{ID: id, Blob: blob, TrackMeta: meta, AddedBy: addedBy, CreatedAt: time.Unix(now.Unix(), 0)}, nil
}

// Tracks returns every Track, oldest first.
func (s *Store) Tracks(ctx context.Context) ([]Track, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+trackColumns+` FROM tracks ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Track{}
	for rows.Next() {
		t, err := scanTrack(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Track returns the Track with that ID.
func (s *Store) Track(ctx context.Context, id int64) (Track, error) {
	t, err := scanTrack(s.db.QueryRowContext(ctx, `SELECT `+trackColumns+` FROM tracks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Track{}, ErrNotFound
	}
	return t, err
}

// CountPlay counts one more play of the Track.
func (s *Store) CountPlay(ctx context.Context, id int64) error {
	return one(s.db.ExecContext(ctx, `UPDATE tracks SET play_count = play_count + 1 WHERE id = ?`, id))
}

// SearchTracks returns up to limit Tracks whose title, artist or album
// contains query, ignoring case (ASCII only), oldest first.
func (s *Store) SearchTracks(ctx context.Context, query string, limit int) ([]Track, error) {
	pattern := "%" + likeEscaper.Replace(query) + "%"
	rows, err := s.db.QueryContext(ctx, `SELECT `+trackColumns+` FROM tracks
		WHERE title LIKE ?1 ESCAPE '\' OR artist LIKE ?1 ESCAPE '\' OR album LIKE ?1 ESCAPE '\'
		ORDER BY id LIMIT ?2`, pattern, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Track{}
	for rows.Next() {
		t, err := scanTrack(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// likeEscaper makes LIKE's wildcards in a query match themselves.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func scanTrack(row interface{ Scan(...any) error }) (Track, error) {
	var t Track
	var durationMs, created int64
	var addedBy sql.NullInt64
	err := row.Scan(&t.ID, &t.Blob, &t.Title, &t.Artist, &t.Album, &durationMs, &addedBy, &created, &t.PlayCount)
	if err != nil {
		return Track{}, err
	}
	t.Duration = time.Duration(durationMs) * time.Millisecond
	t.AddedBy = addedBy.Int64
	t.CreatedAt = time.Unix(created, 0)
	return t, nil
}
