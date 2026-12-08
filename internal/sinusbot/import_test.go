package sinusbot_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/blob"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot/sinusbottest"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// target is an acoustic-bot Host to import into: its database, blob
// store and Owner.
type target struct {
	db    *store.Store
	blobs *blob.Store
	owner store.User
	// tags are the blobs' own tags by SHA-256, as the fake probe reads
	// them.
	tags map[string]audio.Info
}

func newTarget(t *testing.T) *target {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	owner, err := db.CreateFirstOwner(t.Context(), "alice", "hash", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := blob.Open(filepath.Join(dir, "blobs"), filepath.Join(dir, "staging"))
	if err != nil {
		t.Fatal(err)
	}
	return &target{db: db, blobs: blobs, owner: owner, tags: map[string]audio.Info{}}
}

// probe stands in for ffprobe: a file's tags are those registered for its
// SHA-256, and every file is half a second long.
func (tg *target) probe(_ context.Context, path string) (audio.Info, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return audio.Info{}, err
	}
	if strings.HasPrefix(string(b), "not audio") {
		return audio.Info{}, audio.ErrNotAudio
	}
	info := tg.tags[sha(b)]
	info.Duration = 500 * time.Millisecond
	return info, nil
}

func (tg *target) run(t *testing.T, layout sinusbottest.Layout, dryRun bool) sinusbot.ImportReport {
	t.Helper()
	r, err := tg.runErr(t, layout, dryRun)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (tg *target) runErr(t *testing.T, layout sinusbottest.Layout, dryRun bool) (sinusbot.ImportReport, error) {
	t.Helper()
	return sinusbot.Import(t.Context(), sinusbot.ImportOptions{
		DataDir:    layout.DataDir,
		ConfigPath: layout.ConfigPath,
		Store:      tg.db,
		Blobs:      tg.blobs,
		Owner:      tg.owner,
		Probe:      tg.probe,
		DryRun:     dryRun,
	})
}

func sha(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// library is the imported Library as sorted paths: "Rock/Classics/" for
// a folder, "Rock/♪Title" for a Track.
func (tg *target) library(t *testing.T) []string {
	t.Helper()
	folders, err := tg.db.Folders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]store.Folder{}
	for _, f := range folders {
		byID[f.ID] = f
	}
	var path func(id int64) string
	path = func(id int64) string {
		if id == 0 {
			return ""
		}
		return path(byID[id].Parent) + byID[id].Name + "/"
	}
	var out []string
	for _, f := range folders {
		out = append(out, path(f.ID))
	}
	tracks, err := tg.db.Tracks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range tracks {
		out = append(out, path(tr.Folder)+"♪"+tr.Title)
	}
	slices.Sort(out)
	return out
}

// track returns the one imported Track titled title.
func (tg *target) track(t *testing.T, title string) store.Track {
	t.Helper()
	tracks, err := tg.db.Tracks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var found []store.Track
	for _, tr := range tracks {
		if tr.Title == title {
			found = append(found, tr)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d Tracks titled %q, want 1", len(found), title)
	}
	return found[0]
}

func write(t *testing.T, f sinusbottest.Fixture) sinusbottest.Layout {
	t.Helper()
	layout, err := sinusbottest.Write(filepath.Join(t.TempDir(), "sinusbot"), f)
	if err != nil {
		t.Fatal(err)
	}
	return layout
}

func TestImportBringsInTheFoldersAndTracks(t *testing.T) {
	layout := writeSample(t)
	tg := newTarget(t)

	tg.run(t, layout, false)

	want := []string{
		"Empty Folder/",
		"Rock/",
		"Rock/Classics/",
		"Rock/Classics/♪",           // Opus: no title in SinusBot or the blob
		"Rock/Classics/♪Tagged AAC", //
		"Rock/♪",                    // Vorbis
		"Ünïcödé Földer ♫/",
		"Ünïcödé Földer ♫/♪", // the Track with a unicode file name
		"♪Renamed in SinusBot",
		"♪Tagged FLAC",
		"♪Tagged MP3",
		"♪Tagged MP3", // the duplicate on the same blob
		"♪Untagged WAV (titled in SinusBot)",
		`♪Ümlaut "Quoted" Tïtle`,
	}
	slices.Sort(want)
	if got := tg.library(t); !slices.Equal(got, want) {
		t.Errorf("Library =\n%q\nwant\n%q", got, want)
	}
}

func TestImportTakesEachFieldFromSinusBotElseTheBlobsTags(t *testing.T) {
	layout := writeSample(t)
	tg := newTarget(t)
	// SinusBot never read the Vorbis Track's tags; the blob has them.
	tg.tags[sha(sinusbottest.Clip(2))] = audio.Info{Title: "Vorbis Title", Artist: "Vorbis Artist", Album: "Vorbis Album"}
	// The edited Track's own tags lose to SinusBot's edits.
	tg.tags[sha(sinusbottest.Clip(9))] = audio.Info{Title: "Original", Artist: "Original Artist", Album: "Original Album"}
	// The blob's tags fill the fields SinusBot left empty.
	tg.tags[sha(sinusbottest.Clip(6))] = audio.Info{Title: "Tag Title", Artist: "Tag Artist"}

	tg.run(t, layout, false)

	for _, want := range []store.TrackTags{
		{Title: "Vorbis Title", Artist: "Vorbis Artist", Album: "Vorbis Album"},
		{Title: "Renamed in SinusBot", Artist: "Edited Artist", Album: "Edited Album"},
		{Title: "Untagged WAV (titled in SinusBot)", Artist: "Tag Artist"},
	} {
		tr := tg.track(t, want.Title)
		if got := (store.TrackTags{Title: tr.Title, Artist: tr.Artist, Album: tr.Album}); got != want {
			t.Errorf("Track = %+v, want %+v", got, want)
		}
	}
}

func TestImportCarriesPlayCountsAndGivesEverythingToTheOwner(t *testing.T) {
	layout := writeSample(t)
	tg := newTarget(t)

	tg.run(t, layout, false)

	if edited := tg.track(t, "Renamed in SinusBot"); edited.PlayCount != 3 {
		t.Errorf("PlayCount = %d, want SinusBot's 3", edited.PlayCount)
	}
	tracks, err := tg.db.Tracks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range tracks {
		if tr.AddedBy != tg.owner.ID {
			t.Errorf("Track %q added by %d, want the Owner %d", tr.Title, tr.AddedBy, tg.owner.ID)
		}
		rec, err := tg.db.SinusBotImported(t.Context(), "track", tr.ID)
		if err != nil {
			t.Errorf("Track %q: %v, want it marked as imported from SinusBot", tr.Title, err)
		} else if rec.ImportedBy != tg.owner.ID || rec.SinusBotID == "" {
			t.Errorf("Track %q: import record %+v", tr.Title, rec)
		}
	}
	folders, err := tg.db.Folders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range folders {
		if f.CreatedBy != tg.owner.ID {
			t.Errorf("folder %q created by %d, want the Owner", f.Name, f.CreatedBy)
		}
		if _, err := tg.db.SinusBotImported(t.Context(), "folder", f.ID); err != nil {
			t.Errorf("folder %q: %v, want it marked as imported from SinusBot", f.Name, err)
		}
	}
	// The activity log says who imported what.
	logged := tg.activity(t)
	if logged[activity.TrackImported] != 10 || logged[activity.FolderImported] != 4 {
		t.Errorf("activity log = %v, want 10 Tracks and 4 folders imported", logged)
	}
	entries, err := tg.db.Activity(t.Context(), 0, 1)
	if err != nil || len(entries) != 1 || entries[0].Actor != "alice" || entries[0].UserID != tg.owner.ID || entries[0].Subject == "" {
		t.Errorf("latest activity = %+v, %v; want one by alice naming what she imported", entries, err)
	}

	// A re-run logs what it updated, and nothing for what it left alone.
	f := sinusbottest.Sample()
	f.Tracks[0].Title = "MP3, renamed in SinusBot"
	tg.run(t, write(t, f), false)
	logged = tg.activity(t)
	if logged[activity.TrackImported] != 10 || logged[activity.TrackReimported] != 1 || logged[activity.FolderReimported] != 0 {
		t.Errorf("activity log after the re-run = %v, want 1 Track updated", logged)
	}
}

// activity counts the activity log's entries by action.
func (tg *target) activity(t *testing.T) map[activity.Action]int {
	t.Helper()
	entries, err := tg.db.Activity(t.Context(), 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	out := map[activity.Action]int{}
	for _, e := range entries {
		out[e.Action]++
	}
	return out
}

func TestTwoTracksOnOneBlobShareOneStoredBlob(t *testing.T) {
	layout := writeSample(t)
	tg := newTarget(t)

	tg.run(t, layout, false)

	tracks, err := tg.db.Tracks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	clip := sha(sinusbottest.Clip(1))
	var on int
	for _, tr := range tracks {
		if tr.Blob == clip {
			on++
		}
	}
	if on != 2 {
		t.Errorf("%d Tracks on the shared blob, want 2", on)
	}
	stored, err := os.ReadDir(tg.blobs.Dir())
	if err != nil {
		t.Fatal(err)
	}
	// 10 Tracks, 9 distinct clips.
	if len(stored) != 9 {
		t.Errorf("%d blobs stored, want 9", len(stored))
	}
	if b, err := os.ReadFile(filepath.Join(tg.blobs.Dir(), clip)); err != nil || sha(b) != clip {
		t.Errorf("stored blob: %v; want the clip", err)
	}
}

func TestARerunWithoutChangesChangesNothing(t *testing.T) {
	layout := writeSample(t)
	tg := newTarget(t)
	tg.run(t, layout, false)
	before := tg.library(t)

	r := tg.run(t, layout, false)

	if got := tg.library(t); !slices.Equal(got, before) {
		t.Errorf("Library after the re-run =\n%q\nwant\n%q", got, before)
	}
	want := map[string]map[string]int{
		"folder":         {"unchanged": 4},
		"track":          {"unchanged": 10},
		"station":        {"unchanged": 1},
		"stream":         {"listed": 1},
		"playlist":       {"unchanged": 3},
		"playlist entry": {"skipped": 1}, // the radio Station in Playlist A
	}
	if !reflect.DeepEqual(r.Counts, want) {
		t.Errorf("Counts = %v, want %v", r.Counts, want)
	}
	if edited := tg.track(t, "Renamed in SinusBot"); edited.PlayCount != 3 {
		t.Errorf("PlayCount = %d, want still 3", edited.PlayCount)
	}
}

func TestARerunAddsNewItemsAndUpdatesOnlyThoseNotEditedHere(t *testing.T) {
	tg := newTarget(t)
	tg.run(t, writeSample(t), false)

	// In acoustic-bot: one Track edited, one deleted, one folder renamed.
	flac := tg.track(t, "Tagged FLAC")
	if err := tg.db.SetTrackTags(t.Context(), flac.ID, store.TrackTags{Title: "FLAC, fixed here"}); err != nil {
		t.Fatal(err)
	}
	aac := tg.track(t, "Tagged AAC")
	if _, err := tg.db.DeleteItems(t.Context(), store.Items{Tracks: []int64{aac.ID}}, func(store.Deletion) error { return nil }); err != nil {
		t.Fatal(err)
	}
	empty, err := tg.db.FolderNamed(t.Context(), 0, "Empty Folder")
	if err != nil {
		t.Fatal(err)
	}
	if err := tg.db.RenameFolder(t.Context(), empty.ID, "Renamed here"); err != nil {
		t.Fatal(err)
	}

	// In SinusBot meanwhile: those three changed too, another Track and a
	// folder changed, a Track was added and a Track played.
	f := sinusbottest.Sample()
	f.Folders[3].Title = "Empty Folder, renamed in SinusBot"
	f.Folders[2].Title = "Unicode, renamed in SinusBot"
	f.Tracks[3].Title = "AAC, renamed in SinusBot"
	f.Tracks[4].Title = "FLAC, renamed in SinusBot"
	f.Tracks[0].Title, f.Tracks[0].Parent = "MP3, renamed in SinusBot", sinusbottest.FolderRock
	f.Tracks[8].Playcount = 5
	f.Tracks = append(f.Tracks, sinusbottest.Track{
		UUID: "a1b2c3d4-0000-4000-8000-00000000000a", Parent: sinusbottest.FolderClassics,
		Title: "Added later", Audio: sinusbottest.Clip(11), DurationMS: 500,
	})
	r := tg.run(t, write(t, f), false)

	want := []string{
		"Renamed here/", // kept: edited here
		"Rock/",
		"Rock/Classics/",
		"Rock/Classics/♪",
		"Rock/Classics/♪Added later", // new
		"Rock/♪",
		"Rock/♪MP3, renamed in SinusBot", // updated and moved
		"Unicode, renamed in SinusBot/",  // updated
		"Unicode, renamed in SinusBot/♪",
		"♪FLAC, fixed here", // kept: edited here
		"♪Renamed in SinusBot",
		"♪Tagged MP3",
		"♪Untagged WAV (titled in SinusBot)",
		`♪Ümlaut "Quoted" Tïtle`,
		// the AAC Track stays deleted
	}
	slices.Sort(want)
	if got := tg.library(t); !slices.Equal(got, want) {
		t.Errorf("Library =\n%q\nwant\n%q", got, want)
	}
	wantCounts := map[string]map[string]int{
		"folder":  {"unchanged": 2, "updated": 1, "kept": 1},
		"track":   {"added": 1, "updated": 1, "unchanged": 7, "kept": 1, "deleted": 1},
		"station": {"unchanged": 1},
		"stream":  {"listed": 1},
		// Deleting the AAC Track here took it out of Playlist A: an edit.
		"playlist":       {"unchanged": 2, "kept": 1},
		"playlist entry": {"skipped": 1},
	}
	if !reflect.DeepEqual(r.Counts, wantCounts) {
		t.Errorf("Counts = %v, want %v", r.Counts, wantCounts)
	}
	if edited := tg.track(t, "Renamed in SinusBot"); edited.PlayCount != 5 {
		t.Errorf("PlayCount = %d, want SinusBot's 5", edited.PlayCount)
	}
}

func TestPlaysOnBothSidesAddUp(t *testing.T) {
	tg := newTarget(t)
	tg.run(t, writeSample(t), false)
	edited := tg.track(t, "Renamed in SinusBot")
	if err := tg.db.CountPlay(t.Context(), edited.ID); err != nil {
		t.Fatal(err)
	}

	f := sinusbottest.Sample()
	f.Tracks[8].Playcount = 5
	tg.run(t, write(t, f), false)

	// 3 imported, 1 played here, 2 more played in SinusBot.
	if got := tg.track(t, "Renamed in SinusBot").PlayCount; got != 6 {
		t.Errorf("PlayCount = %d, want 6", got)
	}
}

func TestADryRunReportsEverythingAndChangesNothing(t *testing.T) {
	layout := writeSample(t)
	dry, real := newTarget(t), newTarget(t)

	got := dry.run(t, layout, true)
	want := real.run(t, layout, false)

	if !got.DryRun {
		t.Error("DryRun = false")
	}
	if !reflect.DeepEqual(got.Counts, want.Counts) {
		t.Errorf("Counts = %v, want the real run's %v", got.Counts, want.Counts)
	}
	if len(got.Items) != len(want.Items) || len(got.Skipped) != len(want.Skipped) {
		t.Errorf("%d items, %d skipped; want the real run's %d and %d", len(got.Items), len(got.Skipped), len(want.Items), len(want.Skipped))
	}
	if lib := dry.library(t); len(lib) != 0 {
		t.Errorf("Library after a dry run = %q, want empty", lib)
	}
	if logged := dry.activity(t); len(logged) != 0 {
		t.Errorf("activity log after a dry run = %v, want empty", logged)
	}
	if stored, _ := os.ReadDir(dry.blobs.Dir()); len(stored) != 0 {
		t.Errorf("%d blobs stored by a dry run, want none", len(stored))
	}
	// A real run after the dry run adds everything.
	if r := dry.run(t, layout, false); !reflect.DeepEqual(r.Counts, want.Counts) {
		t.Errorf("Counts after the dry run = %v, want %v", r.Counts, want.Counts)
	}
}

func TestImportNeverWritesToTheSource(t *testing.T) {
	layout := writeSample(t)
	before := snapshot(t, layout.Root)
	chmodTree(t, layout.Root, true)
	t.Cleanup(func() { chmodTree(t, layout.Root, false) })

	tg := newTarget(t)
	tg.run(t, layout, false)
	tg.run(t, layout, false)

	if after := snapshot(t, layout.Root); !reflect.DeepEqual(before, after) {
		t.Error("the import changed the SinusBot copy")
	}
}

func TestBlobsThatFailTheirReHashAreReportedAndSkipped(t *testing.T) {
	layout := writeSample(t)
	clip := sha(sinusbottest.Clip(5)) // the FLAC Track's
	if err := os.WriteFile(filepath.Join(layout.DataDir, "store", sinusbottest.BotID, clip), []byte("corrupted"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := sha(sinusbottest.Clip(4)) // the AAC Track's
	if err := os.Remove(filepath.Join(layout.DataDir, "store", sinusbottest.BotID, missing)); err != nil {
		t.Fatal(err)
	}
	tg := newTarget(t)

	r := tg.run(t, layout, false)

	want := []sinusbot.RehashFailure{{Blob: clip, Actual: sha([]byte("corrupted"))}}
	if !reflect.DeepEqual(r.RehashFailures, want) {
		t.Errorf("RehashFailures = %+v, want %+v", r.RehashFailures, want)
	}
	reasons := map[string]string{}
	for _, s := range r.Skipped {
		reasons[s.SinusBotID] = s.Reason
	}
	if !strings.Contains(reasons[sinusbottest.TrackFLAC], "SHA-256") {
		t.Errorf("FLAC Track skipped for %q, want the failed re-hash", reasons[sinusbottest.TrackFLAC])
	}
	if !strings.Contains(reasons[sinusbottest.TrackAAC], "missing") {
		t.Errorf("AAC Track skipped for %q, want the missing blob", reasons[sinusbottest.TrackAAC])
	}
	if r.Counts["track"]["added"] != 8 || r.Counts["track"]["skipped"] != 2 {
		t.Errorf("Track counts = %v, want 8 added and 2 skipped", r.Counts["track"])
	}
	var summary strings.Builder
	if err := r.WriteSummary(&summary); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"summary": summary.String(), "Markdown": r.Markdown()} {
		for _, want := range []string{"Tracks: 8 added, 2 skipped", "failed their SHA-256 re-hash", clip, sinusbottest.TrackAAC} {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q:\n%s", name, want, text)
			}
		}
	}
}

func TestEntriesItCantImportAreSkippedWithAReason(t *testing.T) {
	f := sinusbottest.Sample()
	f.Folders = append(f.Folders, sinusbottest.Folder{External: true, Path: "Artist", Title: "Artist"})
	f.Tracks = append(f.Tracks,
		sinusbottest.Track{External: true, Path: "Artist/song.wav", Title: "External song", Audio: sinusbottest.Clip(13)},
		sinusbottest.Track{UUID: "0a0d0000-0000-4000-8000-000000000001", Title: "Not audio", Audio: []byte("not audio at all")},
	)
	f.Playlists = append(f.Playlists, sinusbottest.Playlist{
		UUID: "b0000000-0000-4000-8000-000000000001", Name: "Mixed",
		Entries: []string{"0a0d0000-0000-4000-8000-000000000001", sinusbottest.TrackFLAC},
	})
	tg := newTarget(t)

	r := tg.run(t, write(t, f), false)

	got := map[string]string{}
	for _, s := range r.Skipped {
		got[s.Name] = s.Kind + ": " + s.Reason
	}
	for name, want := range map[string]string{
		"Artist":                   "folder: in the external music folder; import it with --external",
		"External song":            "track: in the external music folder; import it with --external",
		"Not audio":                "track: its blob isn't audio",
		"Mixed, entry 1":           "playlist entry: it is a Track that isn't imported: its blob isn't audio",
		"Test Playlist A, entry 4": "playlist entry: it is a URL entry, imported as a Station",
	} {
		if !strings.HasPrefix(got[name], want) {
			t.Errorf("%q skipped as %q, want %q…", name, got[name], want)
		}
	}
	if len(r.Skipped) != 5 {
		t.Errorf("%d skipped, want 5: %+v", len(r.Skipped), r.Skipped)
	}
}

func TestFolderNamesTakenBesideThemGetANumber(t *testing.T) {
	f := sinusbottest.Fixture{
		Folders: []sinusbottest.Folder{
			{UUID: "f0000000-0000-4000-8000-000000000001", Title: "Rock"},
			{UUID: "f0000000-0000-4000-8000-000000000002", Title: "rock"},
			{UUID: "f0000000-0000-4000-8000-000000000003", Title: "  "},
			// A folder whose parent isn't in the Library, and one inside
			// itself.
			{UUID: "f0000000-0000-4000-8000-000000000004", Parent: "f0000000-0000-4000-8000-0000000000ff", Title: "Orphan"},
			{UUID: "f0000000-0000-4000-8000-000000000005", Parent: "f0000000-0000-4000-8000-000000000005", Title: "Loop"},
		},
	}
	tg := newTarget(t)
	if _, err := tg.db.CreateFolder(t.Context(), "Rock", 0, tg.owner.ID, time.Now()); err != nil {
		t.Fatal(err)
	}

	r := tg.run(t, write(t, f), false)

	want := []string{"Loop/", "Orphan/", "Rock (2)/", "Rock/", "Untitled folder/", "rock (3)/"}
	if got := tg.library(t); !slices.Equal(got, want) {
		t.Errorf("Library = %q, want %q", got, want)
	}
	if len(r.Notes) != 2 {
		t.Errorf("Notes = %q, want one for the orphan and one for the loop", r.Notes)
	}
	// A re-run keeps the numbered names.
	if r := tg.run(t, write(t, f), false); r.Counts["folder"]["unchanged"] != 5 {
		t.Errorf("re-run Counts = %v, want 5 folders unchanged", r.Counts)
	}
}
