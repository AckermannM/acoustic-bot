package linkjobs_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/progress"
)

// pendingOf is the pending item from item n of job's save.
func pendingOf(job *linkjobs.Job, n string) instance.Track {
	return instance.Track{Pending: job.ID(), URL: track(n), Title: "Item " + n}
}

// awaiting has an Instance wait for item n of job, as when it comes up to
// play, and returns once the wait has begun: the item downloads, or will.
func (f *saveFixture) awaiting(t *testing.T, job *linkjobs.Job, n string) {
	t.Helper()
	heard := make(chan struct{}, 1)
	ctx := progress.With(t.Context(), func(progress.Report) {
		select {
		case heard <- struct{}{}:
		default:
		}
	})
	go func() { _, _ = f.jobs.AwaitPending(ctx, pendingOf(job, n)) }()
	select {
	case <-heard:
	case <-time.After(5 * time.Second):
		t.Fatalf("the wait for item %s never began", n)
	}
}

func (f *saveFixture) downloadedInOrder(t *testing.T, job *linkjobs.Job, want string) {
	t.Helper()
	if _, err := f.ended(t, job); err != nil {
		t.Fatal(err)
	}
	if got := f.tube.downloaded(); got != want {
		t.Errorf("downloaded %s, want %s", got, want)
	}
}

func TestAPendingItemThatComesUpToPlayOutOfOrderIsDownloadedNext(t *testing.T) {
	f := newSaveFixture(t)
	release := f.gate("a")
	job := f.confirmed(t)
	f.downloading(t, "a")
	f.awaiting(t, job, "d")
	release()
	f.downloadedInOrder(t, job, "adbc")
}

func TestAPendingItemThatComesUpNextInTheQueueIsDownloadedNext(t *testing.T) {
	f := newSaveFixture(t)
	release := f.gate("a")
	job := f.confirmed(t)
	f.downloading(t, "a")
	f.jobs.Upcoming(pendingOf(job, "c"))
	release()
	f.downloadedInOrder(t, job, "acbd")
}

func TestThePendingItemThatPlaysIsDownloadedBeforeTheOneThatComesNext(t *testing.T) {
	for _, first := range []string{"plays", "next"} {
		t.Run(first+" first", func(t *testing.T) {
			f := newSaveFixture(t)
			release := f.gate("a")
			job := f.confirmed(t)
			f.downloading(t, "a")
			if first == "plays" {
				f.awaiting(t, job, "d")
				f.jobs.Upcoming(pendingOf(job, "c"))
			} else {
				f.jobs.Upcoming(pendingOf(job, "c"))
				f.awaiting(t, job, "d")
			}
			release()
			f.downloadedInOrder(t, job, "adcb")
		})
	}
}

func TestAPendingItemThatComesUpWhileItDownloadsIsNotDownloadedTwice(t *testing.T) {
	f := newSaveFixture(t)
	release := f.gate("a")
	job := f.confirmed(t)
	f.downloading(t, "a")
	f.awaiting(t, job, "a")
	f.jobs.Upcoming(pendingOf(job, "a"))
	release()
	f.downloadedInOrder(t, job, "abcd")
}

func TestASecondPlaylistSaveBySameUserIsRefusedNamingTheOneThatRuns(t *testing.T) {
	f := newSaveFixture(t)
	release := f.gate("b")
	job := f.confirmed(t)
	f.downloading(t, "b")

	second := f.jobs.Save(t.Context(), home, f.user.ID, creator, linkjobs.TakePlaylists, f.queue.place)
	_, err := f.ended(t, second)
	var saving *linkjobs.SavingError
	if !errors.As(err, &saving) || saving.Job != job.ID() {
		t.Fatalf("second save: %v, want refused naming job %d", err, job.ID())
	}
	if want := "you're already saving Road trip (1 of 4); cancel it or wait"; err.Error() != want {
		t.Errorf("refusal = %q, want %q", err, want)
	}
	if s := second.State(); s.Phase != progress.Failed {
		t.Errorf("second save's state = %+v, want failed", s)
	}
	if got := f.queue.got(); slices.Contains(got, "placed 2") {
		t.Errorf("the Queue heard %q, want nothing of the second playlist", got)
	}
	if _, err := f.db.PlaylistBySourceURL(t.Context(), home); err == nil {
		t.Error("the refused save made its Playlist")
	}
	release()
	if _, err := f.ended(t, job); err != nil {
		t.Fatalf("the first save: %v, want it to carry on", err)
	}
}

func TestConfirmingASecondPlaylistSaveIsRefusedAndKeepsTheOffer(t *testing.T) {
	f := newSaveFixture(t)
	release := f.gate("a")
	job := f.confirmed(t)
	f.downloading(t, "a")

	second := f.jobs.Save(t.Context(), home, f.user.ID, creator, linkjobs.OfferPlaylists, nil)
	if out, err := second.Wait(t.Context()); err != nil || out.Offer == nil {
		t.Fatalf("lookup = %+v, %v; want an offer", out, err)
	}
	_, err := f.jobs.Confirm(context.WithoutCancel(t.Context()), second.ID(), f.user.ID, linkjobs.Save, f.queue.place)
	if want := "you're already saving Road trip (0 of 4); cancel it or wait"; err == nil || err.Error() != want {
		t.Fatalf("Confirm: %v, want %q", err, want)
	}
	if s := second.State(); s.Phase != progress.Offered {
		t.Errorf("second save's state = %+v, want still offered", s)
	}
	release()
	if _, err := f.ended(t, job); err != nil {
		t.Fatal(err)
	}
	if _, err := f.jobs.Confirm(context.WithoutCancel(t.Context()), second.ID(), f.user.ID, linkjobs.Save, f.queue.place); err != nil {
		t.Fatalf("Confirm once the first save ended: %v", err)
	}
	if _, err := f.ended(t, second); err != nil {
		t.Fatal(err)
	}
}

func TestPlaylistSavesByDifferentUsersRunAtTheSameTime(t *testing.T) {
	f := newSaveFixture(t)
	release := f.gate("a")
	defer release()
	job := f.confirmed(t)
	f.downloading(t, "a")

	other, err := f.db.CreateUser(t.Context(), "traveller", "h", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	second := f.jobs.Save(t.Context(), home, other.ID, creator, linkjobs.TakePlaylists, f.queue.place)
	out, err := f.ended(t, second)
	if err != nil || len(out.Saved.Tracks) != 2 {
		t.Fatalf("the other User's save = %+v, %v; want both items saved", out.Saved, err)
	}
	if s := job.State(); s.Phase.Ended() {
		t.Errorf("the first save = %+v, want it still running", s)
	}
}
