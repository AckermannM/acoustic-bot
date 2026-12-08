package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Playlist is a named, ordered list of Tracks in the Library.
type Playlist struct {
	ID   int64
	Name string
	// CreatedBy is the User who created it, 0 if that User is gone, and
	// CreatedByName their username.
	CreatedBy     int64
	CreatedByName string
	CreatedAt     time.Time
	// Length is how many Tracks it has, and Duration how long they last
	// together, as far as the Library knows.
	Length   int
	Duration time.Duration
	// SourceURL is the playlist link it was downloaded from with yt-dlp,
	// which its refresh fetches new items from; "" for one made by hand
	// or imported.
	SourceURL string
}

// selectPlaylists selects Playlists as scanPlaylist reads them; p is the
// Playlist.
const selectPlaylists = `SELECT p.id, p.name, ifnull(p.created_by, 0), ifnull(u.username, ''), p.created_at,
	(SELECT count(*) FROM playlist_tracks pt WHERE pt.playlist_id = p.id),
	(SELECT ifnull(sum(t.duration_ms), 0) FROM playlist_tracks pt JOIN tracks t ON t.id = pt.track_id
		WHERE pt.playlist_id = p.id),
	ifnull(p.source_url, '')
	FROM playlists p LEFT JOIN users u ON u.id = p.created_by`

// Playlists returns every Playlist, by name.
func (s *Store) Playlists(ctx context.Context) ([]Playlist, error) {
	return s.queryPlaylists(ctx, ` ORDER BY p.name COLLATE NOCASE, p.id`)
}

// PlaylistsWithTrack returns the Playlists the Track is in, by name.
func (s *Store) PlaylistsWithTrack(ctx context.Context, trackID int64) ([]Playlist, error) {
	return s.queryPlaylists(ctx, ` WHERE p.id IN (SELECT playlist_id FROM playlist_tracks WHERE track_id = ?)
		ORDER BY p.name COLLATE NOCASE, p.id`, trackID)
}

// Playlist returns the Playlist with that ID.
func (s *Store) Playlist(ctx context.Context, id int64) (Playlist, error) {
	p, err := scanPlaylist(s.db.QueryRowContext(ctx, selectPlaylists+` WHERE p.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Playlist{}, ErrNotFound
	}
	return p, err
}

// PlaylistBySourceURL returns the oldest Playlist downloaded from the
// playlist link; ErrNotFound if there is none.
func (s *Store) PlaylistBySourceURL(ctx context.Context, link string) (Playlist, error) {
	p, err := scanPlaylist(s.db.QueryRowContext(ctx, selectPlaylists+` WHERE p.source_url = ? ORDER BY p.id LIMIT 1`, link))
	if errors.Is(err, sql.ErrNoRows) {
		return Playlist{}, ErrNotFound
	}
	return p, err
}

// PlaylistTracks returns the Playlist's Tracks in order, the same Track as
// often as it appears. A Playlist that doesn't exist has none.
func (s *Store) PlaylistTracks(ctx context.Context, id int64) ([]Track, error) {
	return queryTracks(ctx, s.db, ` JOIN playlist_tracks pt ON pt.track_id = t.id
		WHERE pt.playlist_id = ? ORDER BY pt.position`, id)
}

// CreatePlaylist adds a Playlist with the Tracks trackIDs names, in that
// order. A Track that doesn't exist is ErrNotFound.
func (s *Store) CreatePlaylist(ctx context.Context, name string, trackIDs []int64, by int64, now time.Time) (Playlist, error) {
	return s.CreateLinkPlaylist(ctx, name, "", trackIDs, by, now)
}

// CreateLinkPlaylist adds a Playlist downloaded from the playlist link
// sourceURL, as CreatePlaylist does; "" is none.
func (s *Store) CreateLinkPlaylist(ctx context.Context, name, sourceURL string, trackIDs []int64, by int64, now time.Time) (Playlist, error) {
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO playlists (name, created_by, created_at, source_url)
			VALUES (?, ?, ?, nullif(?, ''))`,
			name, nullID(by), now.Unix(), sourceURL)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		return insertPlaylistTracks(ctx, tx, id, 0, trackIDs)
	})
	if err != nil {
		return Playlist{}, err
	}
	return s.Playlist(ctx, id)
}

// RenamePlaylist renames a Playlist.
func (s *Store) RenamePlaylist(ctx context.Context, id int64, name string) error {
	return one(s.db.ExecContext(ctx, `UPDATE playlists SET name = ? WHERE id = ?`, name, id))
}

// SetPlaylistTracks replaces the Playlist's Tracks with those trackIDs
// names, in that order. A Track that doesn't exist is ErrNotFound, and
// changes nothing.
func (s *Store) SetPlaylistTracks(ctx context.Context, id int64, trackIDs []int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := playlistExists(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM playlist_tracks WHERE playlist_id = ?`, id); err != nil {
			return err
		}
		return insertPlaylistTracks(ctx, tx, id, 0, trackIDs)
	})
}

// AppendToPlaylist adds the Tracks trackIDs names to the end of the
// Playlist, in that order. A Track that doesn't exist is ErrNotFound, and
// changes nothing.
func (s *Store) AppendToPlaylist(ctx context.Context, id int64, trackIDs []int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := playlistExists(ctx, tx, id); err != nil {
			return err
		}
		var next int64
		err := tx.QueryRowContext(ctx, `SELECT ifnull(max(position) + 1, 0) FROM playlist_tracks WHERE playlist_id = ?`, id).Scan(&next)
		if err != nil {
			return err
		}
		return insertPlaylistTracks(ctx, tx, id, next, trackIDs)
	})
}

// DeletePlaylist deletes a Playlist. Instances that had it as their idle
// or startup source are left with nothing.
func (s *Store) DeletePlaylist(ctx context.Context, id int64) error {
	return one(s.db.ExecContext(ctx, `DELETE FROM playlists WHERE id = ?`, id))
}

func playlistExists(ctx context.Context, tx *sql.Tx, id int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM playlists WHERE id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// insertPlaylistTracks puts trackIDs into the Playlist from position from
// on.
func insertPlaylistTracks(ctx context.Context, tx *sql.Tx, id, from int64, trackIDs []int64) error {
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO playlist_tracks (playlist_id, position, track_id) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, t := range trackIDs {
		if _, err := stmt.ExecContext(ctx, id, from+int64(i), t); err != nil {
			return fkErr(err)
		}
	}
	return nil
}

func (s *Store) queryPlaylists(ctx context.Context, rest string, args ...any) ([]Playlist, error) {
	rows, err := s.db.QueryContext(ctx, selectPlaylists+rest, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Playlist{}
	for rows.Next() {
		p, err := scanPlaylist(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanPlaylist(row interface{ Scan(...any) error }) (Playlist, error) {
	var p Playlist
	var created, durationMs int64
	err := row.Scan(&p.ID, &p.Name, &p.CreatedBy, &p.CreatedByName, &created, &p.Length, &durationMs, &p.SourceURL)
	if err != nil {
		return Playlist{}, err
	}
	p.CreatedAt = time.Unix(created, 0)
	p.Duration = time.Duration(durationMs) * time.Millisecond
	return p, nil
}
