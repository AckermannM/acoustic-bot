package sinusbot_test

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot/sinusbottest"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// runWith imports layout with the options o adds: External and DryRun.
func (tg *target) runWith(t *testing.T, layout sinusbottest.Layout, o sinusbot.ImportOptions) (sinusbot.ImportReport, error) {
	t.Helper()
	o.DataDir, o.ConfigPath = layout.DataDir, layout.ConfigPath
	o.Store, o.Blobs, o.Owner, o.Probe = tg.db, tg.blobs, tg.owner, tg.probe
	return sinusbot.Import(t.Context(), o)
}

// folderPath is the path of the folder with that ID, "Rock/Classics/",
// or "" for the top of the Library.
func (tg *target) folderPath(t *testing.T, id int64) string {
	t.Helper()
	folders, err := tg.db.Folders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]store.Folder{}
	for _, f := range folders {
		byID[f.ID] = f
	}
	path := ""
	for id != 0 {
		path = byID[id].Name + "/" + path
		id = byID[id].Parent
	}
	return path
}

// stations is the imported Stations as sorted "Rock/Name <url>".
func (tg *target) stations(t *testing.T) []string {
	t.Helper()
	sts, err := tg.db.Stations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range sts {
		out = append(out, tg.folderPath(t, s.Folder)+s.Name+" <"+s.URL+">")
	}
	slices.Sort(out)
	return out
}

func TestRadioURLEntriesBecomeStationsAndYouTubeOnesAreListedAsStreams(t *testing.T) {
	f := sinusbottest.Sample()
	f.URLs = append(f.URLs,
		sinusbottest.URL{UUID: "c0000000-0000-4000-8000-000000000001", Parent: sinusbottest.FolderClassics,
			Title: "Classic FM", URL: "https://media.example.invalid/classic.aac"},
		sinusbottest.URL{UUID: "c0000000-0000-4000-8000-000000000002", Title: "Short link", URL: "https://youtu.be/jNQXAC9IVRw"},
		sinusbottest.URL{UUID: "c0000000-0000-4000-8000-000000000003", Title: "", URL: "http://untitled.example.invalid/live"},
		sinusbottest.URL{UUID: "c0000000-0000-4000-8000-000000000004", Title: "Local file", URL: "/external/song.mp3"},
	)
	layout := write(t, f)
	tg := newTarget(t)

	r := tg.run(t, layout, false)

	want := []string{
		"Rock/Classics/Classic FM <https://media.example.invalid/classic.aac>",
		"Test Radio Stream <http://radio.example.invalid/stream.mp3>",
		"http://untitled.example.invalid/live <http://untitled.example.invalid/live>",
	}
	if got := tg.stations(t); !slices.Equal(got, want) {
		t.Errorf("Stations =\n%q\nwant\n%q", got, want)
	}
	wantStreams := []sinusbot.StreamEntry{
		{SinusBotID: sinusbottest.URLYouTube, Title: "YouTube URL entry", URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ"},
		{SinusBotID: "c0000000-0000-4000-8000-000000000002", Title: "Short link", URL: "https://youtu.be/jNQXAC9IVRw"},
	}
	if !reflect.DeepEqual(r.Streams, wantStreams) {
		t.Errorf("Streams = %+v, want %+v", r.Streams, wantStreams)
	}
	if got := r.Counts["station"]; !reflect.DeepEqual(got, map[string]int{"added": 3}) {
		t.Errorf("Station counts = %v, want 3 added", got)
	}
	if got := r.Counts["stream"]; !reflect.DeepEqual(got, map[string]int{"listed": 2}) {
		t.Errorf("Stream counts = %v, want 2 listed", got)
	}
	var skipped []string
	for _, s := range r.Skipped {
		if s.Kind == "url" {
			skipped = append(skipped, s.Name+": "+s.Reason)
		}
	}
	if len(skipped) != 1 || !strings.HasPrefix(skipped[0], "Local file: ") {
		t.Errorf("URL entries skipped: %q, want the local file", skipped)
	}
	var summary strings.Builder
	if err := r.WriteSummary(&summary); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"summary": summary.String(), "Markdown": r.Markdown()} {
		for _, want := range []string{"Stations: 3 added", "https://youtu.be/jNQXAC9IVRw", "YouTube URL entry"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q:\n%s", name, want, text)
			}
		}
	}
	if logged := tg.activity(t); logged[activity.StationImported] != 3 {
		t.Errorf("activity log = %v, want 3 Stations imported", logged)
	}
	sts, err := tg.db.Stations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sts {
		if s.AddedBy != tg.owner.ID {
			t.Errorf("Station %q added by %d, want the Owner", s.Name, s.AddedBy)
		}
		if _, err := tg.db.SinusBotImported(t.Context(), "station", s.ID); err != nil {
			t.Errorf("Station %q: %v, want it marked as imported from SinusBot", s.Name, err)
		}
	}

	// A re-run changes nothing and lists the Streams again.
	r = tg.run(t, layout, false)
	if got := r.Counts["station"]; !reflect.DeepEqual(got, map[string]int{"unchanged": 3}) {
		t.Errorf("re-run Station counts = %v, want 3 unchanged", got)
	}
	if len(r.Streams) != 2 {
		t.Errorf("re-run Streams = %+v, want both again", r.Streams)
	}
}

func TestARerunUpdatesStationsNotEditedHere(t *testing.T) {
	f := sinusbottest.Sample()
	f.URLs = append(f.URLs, sinusbottest.URL{UUID: "c0000000-0000-4000-8000-000000000001", Title: "Second", URL: "https://two.example.invalid/"})
	tg := newTarget(t)
	tg.run(t, write(t, f), false)
	sts, err := tg.db.Stations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sts {
		if s.Name == "Second" {
			if err := tg.db.SetStation(t.Context(), s.ID, "Second, edited here", s.URL); err != nil {
				t.Fatal(err)
			}
		}
	}

	f.URLs[0].Title, f.URLs[0].Parent = "Radio, renamed in SinusBot", sinusbottest.FolderRock
	f.URLs[2].Title = "Second, renamed in SinusBot"
	r := tg.run(t, write(t, f), false)

	want := []string{
		"Rock/Radio, renamed in SinusBot <http://radio.example.invalid/stream.mp3>",
		"Second, edited here <https://two.example.invalid/>",
	}
	if got := tg.stations(t); !slices.Equal(got, want) {
		t.Errorf("Stations =\n%q\nwant\n%q", got, want)
	}
	if got := r.Counts["station"]; !reflect.DeepEqual(got, map[string]int{"updated": 1, "kept": 1}) {
		t.Errorf("Station counts = %v, want 1 updated, 1 kept", got)
	}
}

// playlists is the imported Playlists as "Name: title, title, …", by name.
func (tg *target) playlists(t *testing.T) []string {
	t.Helper()
	pls, err := tg.db.Playlists(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range pls {
		tracks, err := tg.db.PlaylistTracks(t.Context(), p.ID)
		if err != nil {
			t.Fatal(err)
		}
		var titles []string
		for _, tr := range tracks {
			titles = append(titles, tr.Title)
		}
		out = append(out, p.Name+": "+strings.Join(titles, ", "))
	}
	return out
}

func TestPlaylistsKeepTheirOrderAndRepeatedTracks(t *testing.T) {
	const dangling = "dead0000-0000-4000-8000-000000000001"
	f := sinusbottest.Sample()
	f.Playlists = append(f.Playlists, sinusbottest.Playlist{
		UUID: "b0000000-0000-4000-8000-000000000001", Name: "With gaps",
		Entries: []string{sinusbottest.TrackEdited, dangling, sinusbottest.URLYouTube, sinusbottest.TrackEdited, sinusbottest.FolderRock},
	})
	layout := write(t, f)
	tg := newTarget(t)

	r := tg.run(t, layout, false)

	want := []string{
		"Empty Playlist: ",
		"Plälist mit Ümlauten ♫: Tagged FLAC, Tagged MP3, Tagged MP3",
		"Test Playlist A: Tagged MP3, Tagged AAC, Renamed in SinusBot", // without its radio Station
		"With gaps: Renamed in SinusBot, Renamed in SinusBot",
	}
	if got := tg.playlists(t); !slices.Equal(got, want) {
		t.Errorf("Playlists =\n%q\nwant\n%q", got, want)
	}
	skipped := map[string]sinusbot.SkippedItem{}
	for _, s := range r.Skipped {
		skipped[s.Name] = s
	}
	for name, want := range map[string]string{
		"Test Playlist A, entry 4": "it is a URL entry, imported as a Station, and Playlists hold only Tracks",
		"With gaps, entry 2":       "a dangling track:// reference",
		"With gaps, entry 3":       "it is a YouTube URL entry, listed as a Stream",
		"With gaps, entry 5":       "it is a folder",
	} {
		if s := skipped[name]; s.Kind != "playlist entry" || !strings.HasPrefix(s.Reason, want) {
			t.Errorf("%q skipped as %+v, want a playlist entry: %q…", name, s, want)
		}
	}
	if s := skipped["With gaps, entry 2"]; s.SinusBotID != dangling {
		t.Errorf("the dangling reference is reported as %q, want %q", s.SinusBotID, dangling)
	}
	if got := r.Counts["playlist"]; !reflect.DeepEqual(got, map[string]int{"added": 4}) {
		t.Errorf("Playlist counts = %v, want 4 added", got)
	}
	pls, err := tg.db.Playlists(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pls {
		if p.CreatedBy != tg.owner.ID {
			t.Errorf("Playlist %q created by %d, want the Owner", p.Name, p.CreatedBy)
		}
		if _, err := tg.db.SinusBotImported(t.Context(), "playlist", p.ID); err != nil {
			t.Errorf("Playlist %q: %v, want it marked as imported from SinusBot", p.Name, err)
		}
	}
	if logged := tg.activity(t); logged[activity.PlaylistImported] != 4 {
		t.Errorf("activity log = %v, want 4 Playlists imported", logged)
	}

	if r := tg.run(t, layout, false); !reflect.DeepEqual(r.Counts["playlist"], map[string]int{"unchanged": 4}) {
		t.Errorf("re-run Playlist counts = %v, want 4 unchanged", r.Counts["playlist"])
	}
	if got := tg.playlists(t); !slices.Equal(got, want) {
		t.Errorf("Playlists after the re-run =\n%q\nwant\n%q", got, want)
	}
}

func TestARerunUpdatesPlaylistsNotEditedHere(t *testing.T) {
	f := sinusbottest.Sample()
	tg := newTarget(t)
	tg.run(t, write(t, f), false)
	pls, err := tg.db.Playlists(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pls {
		switch p.Name {
		case "Empty Playlist":
			if err := tg.db.RenamePlaylist(t.Context(), p.ID, "Filled here"); err != nil {
				t.Fatal(err)
			}
		case "Plälist mit Ümlauten ♫":
			if err := tg.db.DeletePlaylist(t.Context(), p.ID); err != nil {
				t.Fatal(err)
			}
		}
	}

	f.Playlists[0].Name = "A, renamed in SinusBot"
	f.Playlists[0].Entries = []string{sinusbottest.TrackEdited, sinusbottest.TrackTaggedMP3}
	f.Playlists[1].Entries = append(f.Playlists[1].Entries, sinusbottest.TrackEdited)
	f.Playlists[2].Entries = []string{sinusbottest.TrackEdited}
	r := tg.run(t, write(t, f), false)

	want := []string{
		"A, renamed in SinusBot: Renamed in SinusBot, Tagged MP3",
		"Filled here: ",
	}
	if got := tg.playlists(t); !slices.Equal(got, want) {
		t.Errorf("Playlists =\n%q\nwant\n%q", got, want)
	}
	if got := r.Counts["playlist"]; !reflect.DeepEqual(got, map[string]int{"updated": 1, "kept": 1, "deleted": 1}) {
		t.Errorf("Playlist counts = %v, want 1 updated, 1 kept, 1 deleted", got)
	}
}

func TestSFXTracksBecomeSoundsKeepingTheirVolume(t *testing.T) {
	f := sinusbottest.Sample()
	f.Tracks = append(f.Tracks,
		sinusbottest.Track{UUID: "5f000000-0000-4000-8000-000000000001", Title: "Airhorn", Audio: sinusbottest.Clip(12),
			DurationMS: 500, SFX: true, Volume: 80},
		sinusbottest.Track{UUID: "5f000000-0000-4000-8000-000000000002", Audio: sinusbottest.Clip(13), DurationMS: 500, SFX: true},
		// On the same blob as a Track.
		sinusbottest.Track{UUID: "5f000000-0000-4000-8000-000000000003", Title: "Loud", Audio: sinusbottest.Clip(1),
			DurationMS: 500, SFX: true, Volume: 150},
	)
	f.Playlists[0].Entries = append(f.Playlists[0].Entries, "5f000000-0000-4000-8000-000000000001")
	layout := write(t, f)
	tg := newTarget(t)
	tg.tags[sha(sinusbottest.Clip(13))] = audio.Info{Title: "Tagged ding"}

	r := tg.run(t, layout, false)

	sounds, err := tg.db.Sounds(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range sounds {
		got = append(got, fmt.Sprintf("%s %d%% %v by %d", s.Name, s.Volume, s.Duration, s.AddedBy))
		if b, err := os.ReadFile(filepath.Join(tg.blobs.Dir(), s.Blob)); err != nil || sha(b) != s.Blob {
			t.Errorf("Sound %q: its blob isn't stored: %v", s.Name, err)
		}
		if _, err := tg.db.SinusBotImported(t.Context(), "sound", s.ID); err != nil {
			t.Errorf("Sound %q: %v, want it marked as imported from SinusBot", s.Name, err)
		}
	}
	o := tg.owner.ID
	want := []string{
		fmt.Sprintf("Airhorn 80%% 500ms by %d", o),
		fmt.Sprintf("Loud 100%% 500ms by %d", o), // SinusBot's 150 is more than a Sound takes
		fmt.Sprintf("Tagged ding 0%% 500ms by %d", o),
	}
	if !slices.Equal(got, want) {
		t.Errorf("Sounds = %q, want %q", got, want)
	}
	for _, title := range []string{"Airhorn", "Loud", "Tagged ding"} {
		if slices.ContainsFunc(tg.library(t), func(p string) bool { return strings.HasSuffix(p, "♪"+title) }) {
			t.Errorf("the SFX Track %q is also a Track", title)
		}
	}
	if !slices.ContainsFunc(r.Notes, func(n string) bool { return strings.Contains(n, "150") }) {
		t.Errorf("Notes = %q, want one on the volume of 150", r.Notes)
	}
	var reason string
	for _, s := range r.Skipped {
		if s.Name == "Test Playlist A, entry 5" {
			reason = s.Reason
		}
	}
	if !strings.HasPrefix(reason, "it is an SFX Track, imported as a Sound") {
		t.Errorf("the Sound in Playlist A skipped as %q", reason)
	}
	if logged := tg.activity(t); logged[activity.SoundImported] != 3 {
		t.Errorf("activity log = %v, want 3 Sounds imported", logged)
	}

	f.Tracks[10].Volume = 60
	r = tg.run(t, write(t, f), false)
	if got := r.Counts["sound"]; !reflect.DeepEqual(got, map[string]int{"updated": 1, "unchanged": 2}) {
		t.Errorf("re-run Sound counts = %v, want 1 updated, 2 unchanged", got)
	}
}

func TestExternalFolderFilesAreCopiedInWithExternal(t *testing.T) {
	const genre = "2aa31fca5e4f84ebdfaab36c9a6da36cf8d36509" // sha1("Genre")
	f := sinusbottest.Sample()
	f.ExternalFileBase = "/external/"
	f.Folders = append(f.Folders, sinusbottest.Folder{External: true, Path: "Genre", Title: "Genre"})
	f.Tracks = append(f.Tracks,
		sinusbottest.Track{External: true, Path: "Genre/ext-one.wav", Parent: genre, Title: "External One",
			Artist: "Ext Artist", Audio: sinusbottest.Clip(20), DurationMS: 500, Playcount: 2},
		// The same bytes as an uploaded Track.
		sinusbottest.Track{External: true, Path: "Genre/copy of tagged.wav", Parent: genre, Title: "Copy", Audio: sinusbottest.Clip(1)},
		sinusbottest.Track{External: true, Path: "airhorn.wav", Title: "Ext Airhorn", Audio: sinusbottest.Clip(21), SFX: true, Volume: 50},
	)
	// Playlists refer to external files by their 40-hex SHA-1 path id,
	// here in upper case too.
	f.Playlists[0].Entries = append(f.Playlists[0].Entries,
		sha1Hex("Genre/ext-one.wav"), strings.ToUpper(sha1Hex("Genre/ext-one.wav")))
	// An external file gone from the folder since SinusBot indexed it.
	f.Tracks = append(f.Tracks, sinusbottest.Track{External: true, Path: "Genre/gone.wav", Parent: genre, Title: "Gone", Audio: sinusbottest.Clip(22)})
	layout := write(t, f)
	if err := os.Remove(filepath.Join(layout.External, "Genre", "gone.wav")); err != nil {
		t.Fatal(err)
	}
	tg := newTarget(t)

	r, err := tg.runWith(t, layout, sinusbot.ImportOptions{External: layout.External})
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"Genre/", "Genre/♪External One", "Genre/♪Copy"} {
		if !slices.Contains(tg.library(t), want) {
			t.Errorf("Library lacks %q: %q", want, tg.library(t))
		}
	}
	one := tg.track(t, "External One")
	if one.Artist != "Ext Artist" || one.PlayCount != 2 || one.Blob != sha(sinusbottest.Clip(20)) {
		t.Errorf("External One = %+v", one)
	}
	if b, err := os.ReadFile(filepath.Join(tg.blobs.Dir(), one.Blob)); err != nil || sha(b) != one.Blob {
		t.Errorf("External One's blob isn't stored: %v", err)
	}
	if copyOf := tg.track(t, "Copy"); copyOf.Blob != sha(sinusbottest.Clip(1)) {
		t.Errorf("Copy is on blob %s, want the uploaded clip's", copyOf.Blob)
	}
	sounds, err := tg.db.Sounds(t.Context())
	if err != nil || len(sounds) != 1 || sounds[0].Name != "Ext Airhorn" || sounds[0].Volume != 50 {
		t.Errorf("Sounds = %+v, %v; want Ext Airhorn at 50%%", sounds, err)
	}
	if got := tg.playlists(t); !slices.Contains(got, "Test Playlist A: Tagged MP3, Tagged AAC, Renamed in SinusBot, External One, External One") {
		t.Errorf("Playlists = %q, want Playlist A to end with External One twice", got)
	}
	var reason string
	for _, s := range r.Skipped {
		if s.Name == "Gone" {
			reason = s.Reason
		}
	}
	if !strings.Contains(reason, "Genre/gone.wav") {
		t.Errorf("the missing external file skipped as %q, want its path named", reason)
	}

	// A re-run changes nothing.
	r, err = tg.runWith(t, layout, sinusbot.ImportOptions{External: layout.External})
	if err != nil {
		t.Fatal(err)
	}
	for kind, n := range map[string]int{"folder": 5, "track": 12, "sound": 1, "playlist": 3} {
		if got := r.Counts[kind]["unchanged"]; got != n {
			t.Errorf("re-run %s counts = %v, want %d unchanged", kind, r.Counts[kind], n)
		}
	}
}

func TestDryRunsAndRerunsCoverEveryKind(t *testing.T) {
	f := sinusbottest.Sample()
	f.Tracks = append(f.Tracks,
		sinusbottest.Track{UUID: "5f000000-0000-4000-8000-000000000001", Title: "Airhorn", Audio: sinusbottest.Clip(12), SFX: true, Volume: 80},
		sinusbottest.Track{External: true, Path: "ext.wav", Title: "Ext", Audio: sinusbottest.Clip(20)},
	)
	layout := write(t, f)
	dry, real := newTarget(t), newTarget(t)
	opts := sinusbot.ImportOptions{External: layout.External}

	got, err := dry.runWith(t, layout, sinusbot.ImportOptions{External: layout.External, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	want, err := real.runWith(t, layout, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Counts, want.Counts) {
		t.Errorf("dry-run Counts = %v, want the real run's %v", got.Counts, want.Counts)
	}
	if sts, _ := dry.db.Stations(t.Context()); len(sts) != 0 {
		t.Errorf("Stations after a dry run = %+v", sts)
	}
	if sounds, _ := dry.db.Sounds(t.Context()); len(sounds) != 0 {
		t.Errorf("Sounds after a dry run = %+v", sounds)
	}
	if pls, _ := dry.db.Playlists(t.Context()); len(pls) != 0 {
		t.Errorf("Playlists after a dry run = %+v", pls)
	}
	if stored, _ := os.ReadDir(dry.blobs.Dir()); len(stored) != 0 {
		t.Errorf("%d blobs stored by a dry run, want none", len(stored))
	}

	again, err := real.runWith(t, layout, opts)
	if err != nil {
		t.Fatal(err)
	}
	for kind, actions := range again.Counts {
		for action := range actions {
			if action != "unchanged" && action != "listed" && action != "skipped" {
				t.Errorf("re-run: %s %s %d, want everything unchanged", kind, action, actions[action])
			}
		}
	}
}

func sha1Hex(s string) string {
	sum := sha1.Sum([]byte(s)) // SinusBot's id scheme, not a security use
	return hex.EncodeToString(sum[:])
}
