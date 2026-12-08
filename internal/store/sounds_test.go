package store_test

import (
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

// A Sound imported from SinusBot can share its blob with a Track; deleting
// the Track must not let the blob go.
func TestABlobASoundUsesIsNotUnusedWhenItsTrackGoes(t *testing.T) {
	ctx := t.Context()
	s := openStore(t)
	owner, err := s.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	tr := addTrack(t, s, "Airhorn", "")
	if _, err := s.ImportSinusBot(ctx, store.SinusBotImport{
		Owner: owner.ID, Now: now,
		Sounds: []store.SinusBotSound{{ID: "sfx", Name: "Airhorn", Blob: sha64, Duration: 2 * time.Second, Volume: 80}},
	}); err != nil {
		t.Fatal(err)
	}

	d, err := s.DeleteItems(ctx, store.Items{Tracks: []int64{tr.ID}}, func(store.Deletion) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(d.UnusedBlobs) != 0 {
		t.Errorf("UnusedBlobs = %q, want none: the Sound still uses it", d.UnusedBlobs)
	}
	sounds, err := s.Sounds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := store.Sound{Name: "Airhorn", Blob: sha64, Duration: 2 * time.Second, Volume: 80, AddedBy: owner.ID, AddedByName: "alice"}
	if len(sounds) != 1 {
		t.Fatalf("Sounds = %+v, want one", sounds)
	}
	got := sounds[0]
	got.ID, got.CreatedAt = 0, time.Time{}
	if got != want {
		t.Errorf("Sound = %+v, want %+v", got, want)
	}
}
