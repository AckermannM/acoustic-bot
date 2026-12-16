package linkjobs_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// saver is a fake Downloader: the list link is the playlist "Road trip"
// of 87 items, of which 50 would be saved; anything else is one Track.
type saver struct {
	mu    sync.Mutex
	reads int
	saved []string
}

func (s *saver) Look(ctx context.Context, link string, _ int64, _ access.Set) (downloads.Result, *downloads.Listing, error) {
	s.mu.Lock()
	s.reads++
	s.mu.Unlock()
	progress.Tell(ctx, progress.Report{Phase: progress.Reading})
	if link == list {
		return downloads.Result{}, &downloads.Listing{Name: "Road trip", Items: 87, Count: 50,
			Entries: []downloads.Entry{{Link: song, Title: "Song"}}}, nil
	}
	return downloads.Result{Tracks: []store.Track{{ID: 1, Title: link}}, Added: 1}, nil, nil
}

func (s *saver) BeginPlaylist(_ context.Context, l *downloads.Listing, _ int64) (*downloads.PlaylistSave, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = append(s.saved, l.Name)
	return &downloads.PlaylistSave{Playlist: store.Playlist{ID: 1, Name: l.Name}}, nil
}

func (s *saver) SaveItem(context.Context, *downloads.PlaylistSave, int) (store.Track, bool, error) {
	return store.Track{ID: 2, Title: "Song"}, true, nil
}

func (s *saver) counts() (reads int, saved []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads, slices.Clone(s.saved)
}

func TestAPlaylistLinkIsOfferedAndNothingIsFetched(t *testing.T) {
	f := newFixture(t)
	job := f.jobs.Stream(t.Context(), list, 3, linkjobs.OfferPlaylists)
	out, err := job.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if o := out.Offer; o == nil || o.Name != "Road trip" || o.Items != 3 || o.Count != 3 {
		t.Errorf("offer = %+v, want Road trip, 3 items, 3 to queue", o)
	}
	if len(out.Tracks) != 0 {
		t.Errorf("Tracks = %+v, want none before it is confirmed", out.Tracks)
	}
	if s := job.State(); s.Phase != progress.Offered || s.Name != "Road trip" || s.Items != 3 || s.Count != 3 {
		t.Errorf("state = %+v, want it offered with the playlist", s)
	}
	if f.router.stillOpen() != 0 {
		t.Errorf("%d Routes open, want the offered job to hold none", f.router.stillOpen())
	}
	select {
	case <-job.Done():
		t.Error("the offered job has ended, want it waiting for a confirmation")
	default:
	}
}

func TestASingleItemCarriesOnWithoutAnOffer(t *testing.T) {
	f := newFixture(t)
	out, err := f.jobs.Stream(t.Context(), song, 3, linkjobs.OfferPlaylists).Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if out.Offer != nil || len(out.Tracks) != 1 || out.Tracks[0].Title != "Song" {
		t.Errorf("outcome = %+v, want the Stream of Song and no offer", out)
	}
}

func TestConfirmingAnOfferWithinFiveMinutesCarriesOnFromTheHeldListing(t *testing.T) {
	f := newFixture(t)
	f.tube.hang = nil
	job := f.jobs.Stream(t.Context(), list, 3, linkjobs.OfferPlaylists)
	if _, err := job.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.clock.advance(4 * time.Minute)
	confirmed, err := f.jobs.Confirm(t.Context(), job.ID(), 3, linkjobs.Stream, nil)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed != job {
		t.Error("Confirm gave another job")
	}
	out, err := job.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if out.Offer != nil || len(out.Tracks) != 3 || out.Tracks[0].Title != "Song" {
		t.Errorf("outcome = %+v, want the playlist's 3 Streams", out)
	}
	if n := f.tube.read(); n != 1 {
		t.Errorf("the link was read %d times, want once", n)
	}
	got := phases(t, job)
	want := []progress.Phase{progress.Starting, progress.Reading, progress.Reading, progress.Offered, progress.Fetching, progress.Done}
	if !slices.Equal(got, want) {
		t.Errorf("phases = %q, want %q", got, want)
	}
}

func TestConfirmingAnOfferAfterFiveMinutesReadsTheLinkAgain(t *testing.T) {
	f := newFixture(t)
	f.tube.hang = nil
	job := f.jobs.Stream(t.Context(), list, 3, linkjobs.OfferPlaylists)
	if _, err := job.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.clock.advance(6 * time.Minute)
	if _, err := f.jobs.Confirm(t.Context(), job.ID(), 3, linkjobs.Stream, nil); err != nil {
		t.Fatal(err)
	}
	out, err := job.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if out.Offer != nil || len(out.Tracks) != 3 {
		t.Errorf("outcome = %+v, want the playlist's 3 Streams without another offer", out)
	}
	if n := f.tube.read(); n != 2 {
		t.Errorf("the link was read %d times, want twice", n)
	}
}

func TestOnlyWhoeverStartedAJobMayConfirmIt(t *testing.T) {
	f := newFixture(t)
	job := f.jobs.Stream(t.Context(), list, 3, linkjobs.OfferPlaylists)
	if _, err := job.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.jobs.Confirm(t.Context(), job.ID(), 4, linkjobs.Stream, nil); !errors.Is(err, linkjobs.ErrNotYourOffer) {
		t.Errorf("another User confirms: %v, want ErrNotYourOffer", err)
	}
	if _, err := f.jobs.Confirm(t.Context(), job.ID(), 3, linkjobs.Save, nil); !errors.Is(err, linkjobs.ErrNoJob) {
		t.Errorf("confirm it as a save: %v, want ErrNoJob", err)
	}
	if _, err := f.jobs.Confirm(t.Context(), 999, 3, linkjobs.Stream, nil); !errors.Is(err, linkjobs.ErrNoJob) {
		t.Errorf("confirm no job: %v, want ErrNoJob", err)
	}
	if s := job.State(); s.Phase != progress.Offered {
		t.Errorf("phase = %s, want it still offered", s.Phase)
	}
}

func TestARunningJobIsNotConfirmed(t *testing.T) {
	f := newFixture(t)
	job := f.jobs.Stream(t.Context(), slow, 3, linkjobs.OfferPlaylists)
	<-f.tube.started
	if _, err := f.jobs.Confirm(t.Context(), job.ID(), 3, linkjobs.Stream, nil); !errors.Is(err, linkjobs.ErrNotOffered) {
		t.Errorf("confirm a running job: %v, want ErrNotOffered", err)
	}
	job.Cancel()
}

func TestCancellingAnOfferEndsItAndQueuesNothing(t *testing.T) {
	f := newFixture(t)
	job := f.jobs.Stream(t.Context(), list, 3, linkjobs.OfferPlaylists)
	if _, err := job.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := f.jobs.Cancel(job.ID(), 4, false); !errors.Is(err, linkjobs.ErrNotYours) {
		t.Errorf("another User cancels: %v, want ErrNotYours", err)
	}
	if err := f.jobs.Cancel(job.ID(), 3, false); err != nil {
		t.Fatal(err)
	}
	got := phases(t, job)
	if got[len(got)-1] != progress.Cancelled {
		t.Errorf("phases = %q, want it cancelled", got)
	}
	if _, err := f.jobs.Confirm(t.Context(), job.ID(), 3, linkjobs.Stream, nil); !errors.Is(err, linkjobs.ErrNoJob) {
		t.Errorf("confirm the cancelled offer: %v, want ErrNoJob", err)
	}
	if f.router.stillOpen() != 0 {
		t.Errorf("%d Routes open, want none", f.router.stillOpen())
	}
}

func TestAnOfferConfirmedHoursLaterReadsTheLinkAgain(t *testing.T) {
	f := newFixture(t)
	f.tube.hang = nil
	job := f.jobs.Stream(t.Context(), list, 3, linkjobs.OfferPlaylists)
	if _, err := job.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.clock.advance(3 * time.Hour)
	f.jobs.Get(job.ID()) // housekeeping runs
	if s := job.State(); s.Phase != progress.Offered {
		t.Errorf("phase = %s, want it still offered", s.Phase)
	}
	if _, err := f.jobs.Confirm(t.Context(), job.ID(), 3, linkjobs.Stream, nil); err != nil {
		t.Fatalf("confirm after 3 hours: %v", err)
	}
	out, err := job.Wait(t.Context())
	if err != nil || len(out.Tracks) != 3 {
		t.Errorf("outcome = %+v, %v; want the playlist's 3 Streams", out, err)
	}
	if n := f.tube.read(); n != 2 {
		t.Errorf("the link was read %d times, want twice", n)
	}
}

func TestAPlaylistSaveIsOfferedWithHowManyWillBeSaved(t *testing.T) {
	f := newFixture(t)
	s := &saver{}
	f.jobs = linkjobs.New(linkjobs.Options{Saves: s, Now: f.clock.Now})
	job := f.jobs.Save(t.Context(), list, 3, access.Set{}, linkjobs.OfferPlaylists, nil)
	out, err := job.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if o := out.Offer; o == nil || o.Name != "Road trip" || o.Items != 87 || o.Count != 50 {
		t.Errorf("offer = %+v, want Road trip, 87 items, 50 to save", o)
	}
	if _, saved := s.counts(); len(saved) != 0 {
		t.Errorf("saved %q before the offer was confirmed", saved)
	}
	if _, err := f.jobs.Confirm(t.Context(), job.ID(), 3, linkjobs.Save, nil); err != nil {
		t.Fatal(err)
	}
	out, err = job.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if reads, saved := s.counts(); reads != 1 || !slices.Equal(saved, []string{"Road trip"}) || len(out.Saved.Tracks) != 1 {
		t.Errorf("read %d times, saved %q, outcome %+v; want one read and the playlist saved", reads, saved, out)
	}
}

func TestAPlaylistStreamedSkippingItsVideoLeavesItOutOfTheOfferAndTheQueue(t *testing.T) {
	f := newFixture(t)
	f.tube.hang = nil
	// The video that played already, by another link of it.
	played := "https://youtu.be/song?list=PL1"
	job := f.jobs.Stream(t.Context(), list, 3, linkjobs.OfferPlaylists.Skipping(played))
	out, err := job.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if o := out.Offer; o == nil || o.Items != 3 || o.Count != 2 || o.Skipped != 1 {
		t.Errorf("offer = %+v, want 3 items, 2 to queue, 1 skipped", o)
	}
	if _, err := f.jobs.Confirm(t.Context(), job.ID(), 3, linkjobs.Stream, nil); err != nil {
		t.Fatal(err)
	}
	out, err = job.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, tr := range out.Tracks {
		titles = append(titles, tr.Title)
	}
	if !slices.Equal(titles, []string{"Slow", "Three"}) {
		t.Errorf("Tracks = %q, want the playlist but Song, in order", titles)
	}
}

func TestAPlaylistOfOnlyTheSkippedVideoHasNothingElseToStream(t *testing.T) {
	f := newFixture(t)
	f.tube.infos[list] = ytdlp.Info{Type: "playlist", Title: "Single", Entries: []ytdlp.Info{{URL: song, Title: "Song"}}}
	out, err := f.jobs.Stream(t.Context(), list, 3, linkjobs.OfferPlaylists.Skipping(song)).Wait(t.Context())
	if !errors.Is(err, linkjobs.ErrNothingElse) || out.Offer != nil {
		t.Errorf("outcome = %+v, %v; want ErrNothingElse and no offer", out, err)
	}
}

func TestTakingPlaylistsSavesAPlaylistWithoutAnOffer(t *testing.T) {
	f := newFixture(t)
	s := &saver{}
	f.jobs = linkjobs.New(linkjobs.Options{Saves: s, Now: f.clock.Now})
	out, err := f.jobs.Save(t.Context(), list, 3, access.Set{}, linkjobs.TakePlaylists, nil).Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if out.Offer != nil || len(out.Saved.Tracks) != 1 {
		t.Errorf("outcome = %+v, want the playlist saved at once", out)
	}
}
