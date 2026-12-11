package linkjobs_test

import (
	"context"
	"errors"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
)

// curator may also edit their own Playlists, which saving one again
// fills in.
var curator = access.NewSet(access.DownloadToLibrary, access.PlaylistsCreate, access.PlaylistsEditOwn)

// interrupted saves road with item c failing, as a save that stopped
// before c would leave it: a Playlist of a, b and d.
func (f *saveFixture) interrupted(t *testing.T) {
	t.Helper()
	f.tube.mu.Lock()
	f.tube.broken[track("c")] = true
	f.tube.mu.Unlock()
	if _, err := f.ended(t, f.confirmed(t)); err != nil {
		t.Fatal(err)
	}
	f.tube.mu.Lock()
	f.tube.broken[track("c")] = false
	f.tube.mu.Unlock()
}

// playlist is the letters of road's Playlist's items, in order.
func (f *saveFixture) playlist(t *testing.T) string {
	t.Helper()
	p, err := f.db.PlaylistBySourceURL(t.Context(), road)
	if err != nil {
		t.Fatal(err)
	}
	tracks, err := f.db.PlaylistTracks(t.Context(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	var s string
	for _, tr := range tracks {
		s += name(tr.SourceURL)
	}
	return s
}

func TestAPlaylistInTheLibraryIsOfferedAndItsSaveFillsInWhatItMisses(t *testing.T) {
	f := newSaveFixture(t)
	f.interrupted(t)
	f.queue = &queue{db: f.db}

	job := f.jobs.Save(t.Context(), road, f.user.ID, curator, linkjobs.OfferPlaylists, nil)
	out, err := job.Wait(t.Context())
	if err != nil || out.Offer == nil || out.Offer.Count != 4 {
		t.Fatalf("lookup = %+v, %v; want an offer of 4 items", out, err)
	}
	if _, err := f.jobs.Confirm(context.WithoutCancel(t.Context()), job.ID(), f.user.ID, linkjobs.Save, f.queue.place); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ended(t, job); err != nil {
		t.Fatal(err)
	}
	if got := f.queue.got(); len(got) == 0 || got[0] != "placed 4" {
		t.Errorf("the Queue heard %q, want the 4 items placed as pending", got)
	}
	if got := f.playlist(t); got != "abdc" {
		t.Errorf("Playlist holds %s, want abdc: c added, nothing twice", got)
	}
}

func TestASaveOfAPlaylistInTheLibraryCountsAsTheUsersOneSave(t *testing.T) {
	f := newSaveFixture(t)
	f.interrupted(t)
	release := f.gate("c")
	defer release()
	first := f.jobs.Save(t.Context(), road, f.user.ID, curator, linkjobs.TakePlaylists, f.queue.place)
	f.downloading(t, "c")

	second := f.jobs.Save(t.Context(), home, f.user.ID, creator, linkjobs.TakePlaylists, f.queue.place)
	var saving *linkjobs.SavingError
	if _, err := f.ended(t, second); !errors.As(err, &saving) || saving.Job != first.ID() {
		t.Errorf("second save: %v, want refused naming job %d", err, first.ID())
	}
}
