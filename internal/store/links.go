package store

import (
	"context"
	"errors"
)

// DefaultLinkPlaylistMax is how many items of a playlist link are
// downloaded to the Library until an Owner sets another cap (PRD 4.5).
const DefaultLinkPlaylistMax = 100

// MaxLinkPlaylistMax bounds the cap.
const MaxLinkPlaylistMax = 5000

// ErrBadLinkPlaylistMax refuses a cap below 1 or above
// MaxLinkPlaylistMax.
var ErrBadLinkPlaylistMax = errors.New("the playlist cap must be between 1 and 5000")

const linkPlaylistMaxKey = "links.playlist_max"

// LinkPlaylistMax returns how many items of a playlist link are
// downloaded to the Library, and how many a refresh looks at.
func (s *Store) LinkPlaylistMax(ctx context.Context) (int, error) {
	n := DefaultLinkPlaylistMax
	if _, err := s.Setting(ctx, linkPlaylistMaxKey, &n); err != nil {
		return 0, err
	}
	return n, nil
}

// SetLinkPlaylistMax sets the cap, or returns ErrBadLinkPlaylistMax.
func (s *Store) SetLinkPlaylistMax(ctx context.Context, n int) error {
	if n < 1 || n > MaxLinkPlaylistMax {
		return ErrBadLinkPlaylistMax
	}
	return s.SetSetting(ctx, linkPlaylistMaxKey, n)
}
