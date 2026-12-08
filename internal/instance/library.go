package instance

import (
	"context"
	"errors"
	"fmt"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

// LibraryStore is what a Library needs from the database.
type LibraryStore interface {
	Instance(ctx context.Context, id int64) (store.Instance, error)
	Track(ctx context.Context, id int64) (store.Track, error)
	Playlist(ctx context.Context, id int64) (store.Playlist, error)
	PlaylistTracks(ctx context.Context, id int64) ([]store.Track, error)
}

// Library turns the Library's Tracks and Playlists into what Instances
// play.
type Library struct {
	Store LibraryStore
	// TrackPath returns the file a Track's blob is in.
	TrackPath func(blob string) (string, error)
}

// Track returns the Library's Track with that ID as Instances play it, or
// store.ErrNotFound.
func (l Library) Track(ctx context.Context, id int64) (Track, error) {
	t, err := l.Store.Track(ctx, id)
	if err != nil {
		return Track{}, err
	}
	return l.Playable(t)
}

// Playlist returns the Playlist with that ID as Instances play it, or
// store.ErrNotFound.
func (l Library) Playlist(ctx context.Context, id int64) (Playlist, error) {
	p, err := l.Store.Playlist(ctx, id)
	if err != nil {
		return Playlist{}, err
	}
	tracks, err := l.Store.PlaylistTracks(ctx, id)
	if err != nil {
		return Playlist{}, err
	}
	out := Playlist{ID: p.ID, Name: p.Name, Tracks: make([]Track, 0, len(tracks))}
	for _, t := range tracks {
		pt, err := l.Playable(t)
		if err != nil {
			return Playlist{}, err
		}
		out.Tracks = append(out.Tracks, pt)
	}
	return out, nil
}

// Source returns the Track or Playlist src names; one that is gone is
// nothing.
func (l Library) Source(ctx context.Context, src store.Source) (Source, error) {
	switch {
	case src.Track != 0:
		t, err := l.Track(ctx, src.Track)
		if errors.Is(err, store.ErrNotFound) {
			return Source{}, nil
		}
		return Source{Track: &t}, err
	case src.Playlist != 0:
		p, err := l.Playlist(ctx, src.Playlist)
		if errors.Is(err, store.ErrNotFound) {
			return Source{}, nil
		}
		return Source{Playlist: &p}, err
	}
	return Source{}, nil
}

// Fallback is an Options.Fallback: the Instance's startup source when it
// connects, or its idle source when it has one and no startup source; its
// idle source otherwise.
func (l Library) Fallback(ctx context.Context, id int64, startup bool) (Source, error) {
	in, err := l.Store.Instance(ctx, id)
	if err != nil {
		return Source{}, err
	}
	src := in.Settings.IdleSource
	if startup && !in.Settings.StartupSource.IsZero() {
		src = in.Settings.StartupSource
	}
	return l.Source(ctx, src)
}

// Playable returns the Library's Track t as Instances play it.
func (l Library) Playable(t store.Track) (Track, error) {
	path, err := l.TrackPath(t.Blob)
	if err != nil {
		return Track{}, fmt.Errorf("find the audio of Track %d: %w", t.ID, err)
	}
	return NewTrack(t, path), nil
}
