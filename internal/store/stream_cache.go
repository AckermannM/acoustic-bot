package store

import (
	"context"
	"errors"
)

// StreamCacheLimits are the Host setting that bounds the Stream cache
// (PRD 4.5): it keeps a Stream's audio at most MaxAgeDays after it was
// last used, and holds at most MaxGB.
type StreamCacheLimits struct {
	MaxAgeDays int     `json:"maxAgeDays"`
	MaxGB      float64 `json:"maxGB"`
}

// DefaultStreamCacheLimits hold until an Owner sets others.
var DefaultStreamCacheLimits = StreamCacheLimits{MaxAgeDays: 7, MaxGB: 5}

// ErrBadStreamCacheLimits refuses limits that aren't both above 0.
var ErrBadStreamCacheLimits = errors.New("the Stream cache's limits must both be above 0")

const streamCacheKey = "stream_cache"

// StreamCacheLimits returns the Stream cache's limits.
func (s *Store) StreamCacheLimits(ctx context.Context) (StreamCacheLimits, error) {
	l := DefaultStreamCacheLimits
	if _, err := s.Setting(ctx, streamCacheKey, &l); err != nil {
		return StreamCacheLimits{}, err
	}
	return l, nil
}

// SetStreamCacheLimits sets the Stream cache's limits, or returns
// ErrBadStreamCacheLimits.
func (s *Store) SetStreamCacheLimits(ctx context.Context, l StreamCacheLimits) error {
	if l.MaxAgeDays <= 0 || l.MaxGB <= 0 {
		return ErrBadStreamCacheLimits
	}
	return s.SetSetting(ctx, streamCacheKey, l)
}
