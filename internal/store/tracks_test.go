package store_test

import (
	"slices"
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

func searchTitles(t *testing.T, s *store.Store, q string) []string {
	t.Helper()
	hits, err := s.SearchLibrary(t.Context(), q, 10)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range hits.Tracks {
		out = append(out, h.Title)
	}
	for _, f := range hits.Folders {
		out = append(out, "folder "+f.Name)
	}
	return out
}

func TestTheSearchIndexIsBuiltWhenTheStoreOpens(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	addTrack(t, s, "Black Dog", "Led Zeppelin")
	if _, err := s.CreateFolder(ctx, "Blues", 0, 0, now); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = openStoreIn(t, dir)
	if got := searchTitles(t, s, "bl"); !slices.Equal(got, []string{"Black Dog", "folder Blues"}) {
		t.Errorf("after reopening: %v, want the Track and the folder", got)
	}
}

func TestTracksThatMatchAlikeGoToTheMorePlayed(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	addTrack(t, s, "Song A", "")
	played := addTrack(t, s, "Song B", "")
	addTrack(t, s, "Song", "")
	if got := searchTitles(t, s, "song"); !slices.Equal(got, []string{"Song", "Song A", "Song B"}) {
		t.Errorf("unplayed: %v, want the shortest title first, then the oldest", got)
	}
	if err := s.CountPlay(ctx, played.ID); err != nil {
		t.Fatal(err)
	}
	if got := searchTitles(t, s, "song"); !slices.Equal(got, []string{"Song B", "Song", "Song A"}) {
		t.Errorf("after a play: %v, want the played Track first", got)
	}
}
