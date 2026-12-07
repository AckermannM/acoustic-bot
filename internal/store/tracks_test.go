package store_test

import (
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

func addTrack(t *testing.T, s *store.Store, title, artist string) store.Track {
	t.Helper()
	u, err := s.UserByUsername(t.Context(), "curator")
	if err != nil {
		if u, err = s.CreateUser(t.Context(), "curator", "h", now); err != nil {
			t.Fatal(err)
		}
	}
	tr, err := s.CreateTrack(t.Context(), sha64, 0, store.TrackMeta{Title: title, Artist: artist, Duration: time.Minute}, u.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

const sha64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestEachPlayOfATrackIsCounted(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	tr := addTrack(t, s, "Song", "")

	for range 3 {
		if err := s.CountPlay(ctx, tr.ID); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Track(ctx, tr.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlayCount != 3 {
		t.Errorf("play count = %d, want 3", got.PlayCount)
	}
}

func TestTracksAreFoundByTitleOrArtist(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	addTrack(t, s, "Blue Monday", "New Order")
	addTrack(t, s, "Ceremony", "New Order")
	addTrack(t, s, "100% Pure", "Someone_Else")

	titles := func(q string) []string {
		t.Helper()
		found, err := s.SearchTracks(ctx, q, 10)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, tr := range found {
			out = append(out, tr.Title)
		}
		return out
	}
	if got := titles("new order"); len(got) != 2 || got[0] != "Blue Monday" {
		t.Errorf("by artist = %v, want both New Order Tracks, oldest first", got)
	}
	if got := titles("MONDAY"); len(got) != 1 {
		t.Errorf("by title = %v, want Blue Monday", got)
	}
	// LIKE wildcards in the query are literal.
	if got := titles("%"); len(got) != 1 || got[0] != "100% Pure" {
		t.Errorf("%% = %v, want only the title with a percent sign", got)
	}
	if got := titles("_"); len(got) != 1 {
		t.Errorf("_ = %v, want only the artist with an underscore", got)
	}
	// Every word must match, in any field and any order.
	if got := titles("order  monday"); len(got) != 1 || got[0] != "Blue Monday" {
		t.Errorf("two words = %v, want only Blue Monday", got)
	}
	if got := titles("  "); len(got) != 0 {
		t.Errorf("blank query = %v, want nothing", got)
	}
}
