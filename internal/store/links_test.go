package store_test

import (
	"errors"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestATrackFromALinkIsFoundByItsSourceURL(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	const link = "https://www.youtube.com/watch?v=abc"
	if _, err := s.TrackBySourceURL(ctx, link); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v before any Track has the link, want ErrNotFound", err)
	}
	addTrack(t, s, "Uploaded", "")
	tr, err := s.CreateTrack(ctx, sha64, 0, store.TrackMeta{Title: "Song", SourceURL: link}, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	if tr.SourceURL != link {
		t.Errorf("source URL = %q, want %q", tr.SourceURL, link)
	}
	got, err := s.TrackBySourceURL(ctx, link)
	if err != nil || got.ID != tr.ID {
		t.Errorf("TrackBySourceURL = %+v, %v, want Track %d", got, err, tr.ID)
	}
}

func TestAPlaylistFromALinkKeepsItsSourceURL(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	tr := addTrack(t, s, "Song", "")
	const link = "https://www.youtube.com/playlist?list=mix"
	p, err := s.CreateLinkPlaylist(ctx, "Mix", link, []int64{tr.ID}, tr.AddedBy, now)
	if err != nil {
		t.Fatal(err)
	}
	if p.SourceURL != link || p.Length != 1 {
		t.Errorf("Playlist = %+v, want the link and 1 Track", p)
	}
	got, err := s.PlaylistBySourceURL(ctx, link)
	if err != nil || got.ID != p.ID {
		t.Errorf("PlaylistBySourceURL = %+v, %v, want Playlist %d", got, err, p.ID)
	}
	plain, err := s.CreatePlaylist(ctx, "Plain", nil, tr.AddedBy, now)
	if err != nil {
		t.Fatal(err)
	}
	if plain.SourceURL != "" {
		t.Errorf("a Playlist made by hand has source URL %q", plain.SourceURL)
	}
}

func TestThePlaylistLinkCapIs100UntilAnOwnerSetsAnother(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	if n, err := s.LinkPlaylistMax(ctx); err != nil || n != 100 {
		t.Fatalf("cap = %d, %v, want 100", n, err)
	}
	if err := s.SetLinkPlaylistMax(ctx, 0); !errors.Is(err, store.ErrBadLinkPlaylistMax) {
		t.Errorf("setting 0: err = %v, want ErrBadLinkPlaylistMax", err)
	}
	if err := s.SetLinkPlaylistMax(ctx, 250); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.LinkPlaylistMax(ctx); n != 250 {
		t.Errorf("cap = %d, want 250", n)
	}
}
