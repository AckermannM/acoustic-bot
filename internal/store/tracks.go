package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxTagRunes bounds a title, artist or album, and a folder name, taken
// from a file or a link.
const MaxTagRunes = 255

// CleanTag cleans up a piece of metadata from a file or a link: valid
// UTF-8, trimmed and not overly long.
func CleanTag(s string) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, "\uFFFD"))
	if utf8.RuneCountInString(s) > MaxTagRunes {
		s = string([]rune(s)[:MaxTagRunes])
	}
	return s
}

// TrackMeta is a Track's metadata.
type TrackMeta struct {
	Title    string
	Artist   string
	Album    string
	Duration time.Duration
	// HasCover reports whether the blob has cover art.
	HasCover bool
	// SourceURL is the link the Track was downloaded from with yt-dlp,
	// "" for one uploaded or imported.
	SourceURL string
}

// Track is one playable piece of music in the Library.
type Track struct {
	ID int64
	// Blob is the SHA-256 of the Track's audio, its name in the blob
	// store.
	Blob string
	TrackMeta
	// Folder is the folder it is in, 0 at the top of the Library.
	Folder int64
	// AddedBy is the User who added it, 0 if that User is gone, and
	// AddedByName their username.
	AddedBy     int64
	AddedByName string
	CreatedAt   time.Time
	// PlayCount is how often it has started playing, on any Instance.
	PlayCount int64
}

// selectTracks selects Tracks with their adder's username, as scanTrack
// reads them; t is the Track.
const selectTracks = `SELECT t.id, t.blob, t.title, t.artist, t.album, t.duration_ms, t.has_cover,
	ifnull(t.folder_id, 0), t.added_by, ifnull(u.username, ''), t.created_at, t.play_count, ifnull(t.source_url, '')
	FROM tracks t LEFT JOIN users u ON u.id = t.added_by`

// CreateTrack adds a Track on the blob with that hash, in folder, or at
// the top of the Library for 0. A folder or User that doesn't exist is
// ErrNotFound.
func (s *Store) CreateTrack(ctx context.Context, blob string, folder int64, meta TrackMeta, addedBy int64, now time.Time) (Track, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO tracks (blob, folder_id, title, artist, album, duration_ms, has_cover, added_by, created_at, source_url)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, nullif(?, ''))`,
		blob, nullID(folder), meta.Title, meta.Artist, meta.Album, meta.Duration.Milliseconds(), meta.HasCover,
		nullID(addedBy), now.Unix(), meta.SourceURL)
	if err != nil {
		return Track{}, fkErr(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Track{}, err
	}
	if err := s.reindexTrack(ctx, id); err != nil {
		return Track{}, err
	}
	s.libraryChanged(folder)
	return s.Track(ctx, id)
}

// TrackTags are a Track's metadata that people edit.
type TrackTags struct {
	Title  string
	Artist string
	Album  string
}

// SetTrackTags changes a Track's title, artist and album. Its blob stays
// as it is.
func (s *Store) SetTrackTags(ctx context.Context, id int64, tags TrackTags) error {
	var folder int64
	err := s.db.QueryRowContext(ctx, `UPDATE tracks SET title = ?, artist = ?, album = ? WHERE id = ?
		RETURNING ifnull(folder_id, 0)`,
		tags.Title, tags.Artist, tags.Album, id).Scan(&folder)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := s.reindexTrack(ctx, id); err != nil {
		return err
	}
	s.libraryChanged(folder)
	return nil
}

// MoveTrack moves a Track into folder, or to the top of the Library for 0.
// A Track or folder that doesn't exist is ErrNotFound.
func (s *Store) MoveTrack(ctx context.Context, id, folder int64) error {
	_, err := s.MoveItems(ctx, Items{Tracks: []int64{id}}, folder)
	return err
}

// Tracks returns every Track, oldest first.
func (s *Store) Tracks(ctx context.Context) ([]Track, error) {
	return queryTracks(ctx, s.db, ` ORDER BY t.id`)
}

// Track returns the Track with that ID.
func (s *Store) Track(ctx context.Context, id int64) (Track, error) {
	t, err := scanTrack(s.db.QueryRowContext(ctx, selectTracks+` WHERE t.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Track{}, ErrNotFound
	}
	return t, err
}

// TrackOnBlobIn returns the oldest Track on the blob with that hash in
// folder, or at the top of the Library for 0; ErrNotFound if there is
// none.
func (s *Store) TrackOnBlobIn(ctx context.Context, blob string, folder int64) (Track, error) {
	t, err := scanTrack(s.db.QueryRowContext(ctx, selectTracks+` WHERE t.blob = ? AND t.folder_id IS ? ORDER BY t.id LIMIT 1`,
		blob, nullID(folder)))
	if errors.Is(err, sql.ErrNoRows) {
		return Track{}, ErrNotFound
	}
	return t, err
}

// TrackBySourceURL returns the oldest Track downloaded from link;
// ErrNotFound if there is none.
func (s *Store) TrackBySourceURL(ctx context.Context, link string) (Track, error) {
	t, err := scanTrack(s.db.QueryRowContext(ctx, selectTracks+` WHERE t.source_url = ? ORDER BY t.id LIMIT 1`, link))
	if errors.Is(err, sql.ErrNoRows) {
		return Track{}, ErrNotFound
	}
	return t, err
}

// CountPlay counts one more play of the Track.
func (s *Store) CountPlay(ctx context.Context, id int64) error {
	if err := one(s.db.ExecContext(ctx, `UPDATE tracks SET play_count = play_count + 1 WHERE id = ?`, id)); err != nil {
		return err
	}
	return s.reindexTrack(ctx, id)
}

// queryer runs queries: the database or a transaction.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// queryTracks returns the Tracks selectTracks+rest selects.
func queryTracks(ctx context.Context, q queryer, rest string, args ...any) ([]Track, error) {
	rows, err := q.QueryContext(ctx, selectTracks+rest, args...)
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

func scanTrack(row interface{ Scan(...any) error }) (Track, error) {
	var t Track
	var durationMs, created int64
	var addedBy sql.NullInt64
	err := row.Scan(&t.ID, &t.Blob, &t.Title, &t.Artist, &t.Album, &durationMs, &t.HasCover,
		&t.Folder, &addedBy, &t.AddedByName, &created, &t.PlayCount, &t.SourceURL)
	if err != nil {
		return Track{}, err
	}
	t.Duration = time.Duration(durationMs) * time.Millisecond
	t.AddedBy = addedBy.Int64
	t.CreatedAt = time.Unix(created, 0)
	return t, nil
}
