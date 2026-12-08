package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/AckermannM/acoustic-bot/internal/fuzzy"
)

// FolderHit is a folder whose name a search matched.
type FolderHit struct {
	Folder
	// NameMatches are the matched runes of its name.
	NameMatches []int
}

// TrackHit is a Track a search matched.
type TrackHit struct {
	Track
	// Score is how well it matched; see fuzzy.Close.
	Score   int
	Matches TrackMatches
}

// TrackMatches are the matched runes of a Track's title, artist and
// album, each counted from the field's start.
type TrackMatches struct {
	Title, Artist, Album []int
}

// LibraryHits are what a search of the Library found.
type LibraryHits struct {
	// Folders are every folder whose name matches, best first.
	Folders []FolderHit
	// Tracks are the best matching Tracks, best first.
	Tracks []TrackHit
	// More reports whether more Tracks matched than were returned.
	More bool
}

// SearchLibrary ranks the Library fzf-style for query (see package fuzzy):
// every folder whose name matches, and the best limit Tracks by their
// title, artist and album together. Tracks that match alike go to the more
// played, then the shorter title. A query without words finds nothing.
func (s *Store) SearchLibrary(ctx context.Context, query string, limit int) (LibraryHits, error) {
	folderIDs, folderPos, trackHits, trackIDs, more := s.index.search(fuzzy.NewQuery(query), limit)
	out := LibraryHits{Folders: []FolderHit{}, Tracks: []TrackHit{}, More: more}

	folders, err := s.queryFolders(ctx, ` WHERE f.id IN (`+placeholders(len(folderIDs))+`)`, anys(folderIDs)...)
	if err != nil {
		return LibraryHits{}, err
	}
	byID := map[int64]Folder{}
	for _, f := range folders {
		byID[f.ID] = f
	}
	for i, id := range folderIDs {
		// One deleted since it was ranked is left out.
		if f, ok := byID[id]; ok {
			out.Folders = append(out.Folders, FolderHit{Folder: f, NameMatches: folderPos[i]})
		}
	}

	tracks, err := queryTracks(ctx, s.db, ` WHERE t.id IN (`+placeholders(len(trackIDs))+`)`, anys(trackIDs)...)
	if err != nil {
		return LibraryHits{}, err
	}
	tracksByID := map[int64]Track{}
	for _, t := range tracks {
		tracksByID[t.ID] = t
	}
	for _, h := range trackHits {
		if t, ok := tracksByID[h.ID]; ok {
			h.Track = t
			out.Tracks = append(out.Tracks, h)
		}
	}
	return out, nil
}

// placeholders returns n comma-separated SQL parameters.
func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func anys(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// searchIndex holds the searchable text of every Track and folder in
// memory, so a search scores them all without the database. The store
// keeps it current on every change to a Track's tags or play count and to
// a folder's name, and on every create and delete.
type searchIndex struct {
	mu      sync.RWMutex
	tracks  map[int64]indexedTrack
	folders map[int64]fuzzy.Text
}

// indexedTrack is a Track as the index holds it: its title, artist and
// album joined by tabs, which no query matches.
type indexedTrack struct {
	text fuzzy.Text
	// titleLen and artistLen, in runes, split the matched positions back
	// into fields.
	titleLen, artistLen int
	playCount           int64
}

func newIndexedTrack(title, artist, album string, playCount int64) indexedTrack {
	return indexedTrack{
		text:      fuzzy.NewText(title + "\t" + artist + "\t" + album),
		titleLen:  utf8.RuneCountInString(title),
		artistLen: utf8.RuneCountInString(artist),
		playCount: playCount,
	}
}

// split returns pos, positions in the joined text, as positions in each
// field.
func (t indexedTrack) split(pos []int) TrackMatches {
	m := TrackMatches{Title: []int{}, Artist: []int{}, Album: []int{}}
	artistAt, albumAt := t.titleLen+1, t.titleLen+1+t.artistLen+1
	for _, p := range pos {
		switch {
		case p < t.titleLen:
			m.Title = append(m.Title, p)
		case p < albumAt-1:
			m.Artist = append(m.Artist, p-artistAt)
		default:
			m.Album = append(m.Album, p-albumAt)
		}
	}
	return m
}

// loadIndex fills the search index from the database.
func (s *Store) loadIndex(ctx context.Context) error {
	ix := &searchIndex{tracks: map[int64]indexedTrack{}, folders: map[int64]fuzzy.Text{}}
	rows, err := s.db.QueryContext(ctx, `SELECT id, title, artist, album, play_count FROM tracks`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, plays int64
		var title, artist, album string
		if err := rows.Scan(&id, &title, &artist, &album, &plays); err != nil {
			return err
		}
		ix.tracks[id] = newIndexedTrack(title, artist, album, plays)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	folders, err := s.queryFolders(ctx, ``)
	if err != nil {
		return err
	}
	for _, f := range folders {
		ix.folders[f.ID] = fuzzy.NewText(f.Name)
	}
	s.index = ix
	return nil
}

// reindexTrack brings the Track with that ID up to date in the index,
// or drops it once it is gone. The index stays locked while the row is
// read, so that of two changes racing, the later read is indexed last.
func (s *Store) reindexTrack(ctx context.Context, id int64) error {
	ix := s.index
	ix.mu.Lock()
	defer ix.mu.Unlock()
	var plays int64
	var title, artist, album string
	err := s.db.QueryRowContext(ctx, `SELECT title, artist, album, play_count FROM tracks WHERE id = ?`, id).
		Scan(&title, &artist, &album, &plays)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		delete(ix.tracks, id)
	case err != nil:
		return err
	default:
		ix.tracks[id] = newIndexedTrack(title, artist, album, plays)
	}
	return nil
}

// reindexFolder brings the folder with that ID up to date in the index,
// or drops it once it is gone.
func (s *Store) reindexFolder(ctx context.Context, id int64) error {
	ix := s.index
	ix.mu.Lock()
	defer ix.mu.Unlock()
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT name FROM folders WHERE id = ?`, id).Scan(&name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		delete(ix.folders, id)
	case err != nil:
		return err
	default:
		ix.folders[id] = fuzzy.NewText(name)
	}
	return nil
}

// search ranks the index for q: the IDs of the matching folders, best
// first, with their matched positions; the best limit Tracks (their
// Track left empty); and whether more Tracks matched.
func (ix *searchIndex) search(q fuzzy.Query, limit int) (folderIDs []int64, folderPos [][]int, tracks []TrackHit, trackIDs []int64, more bool) {
	if q.Empty() {
		return nil, nil, nil, nil, false
	}
	ix.mu.RLock()
	defer ix.mu.RUnlock()

	type folderHit struct {
		id  int64
		len int
		res fuzzy.Result
	}
	var fh []folderHit
	for id, name := range ix.folders {
		if r, ok := q.Match(name); ok {
			fh = append(fh, folderHit{id, name.Len(), r})
		}
	}
	slices.SortFunc(fh, func(a, b folderHit) int {
		return cmp.Or(b.res.Score-a.res.Score, a.len-b.len, cmp.Compare(a.id, b.id))
	})
	for _, h := range fh {
		folderIDs = append(folderIDs, h.id)
		folderPos = append(folderPos, h.res.Positions)
	}

	type trackHit struct {
		id  int64
		t   indexedTrack
		res fuzzy.Result
	}
	var th []trackHit
	for id, t := range ix.tracks {
		if r, ok := q.Match(t.text); ok {
			th = append(th, trackHit{id, t, r})
		}
	}
	slices.SortFunc(th, func(a, b trackHit) int {
		return cmp.Or(b.res.Score-a.res.Score, cmp.Compare(b.t.playCount, a.t.playCount),
			a.t.titleLen-b.t.titleLen, cmp.Compare(a.id, b.id))
	})
	if len(th) > limit {
		th, more = th[:limit], true
	}
	for _, h := range th {
		tracks = append(tracks, TrackHit{Track: Track{ID: h.id}, Score: h.res.Score, Matches: h.t.split(h.res.Positions)})
		trackIDs = append(trackIDs, h.id)
	}
	return folderIDs, folderPos, tracks, trackIDs, more
}
