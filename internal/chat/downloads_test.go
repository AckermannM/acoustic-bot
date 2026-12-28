package chat_test

import (
	"context"
	"errors"

	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/chat"
	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// downloader is a fake chat.Downloads: "https://x/playlist" is a playlist of
// three saved as Playlist 9, "https://x/old" is in the Library already,
// "https://x/none" is refused as no Egress would take it, "https://x/off"
// as if downloading links went off before it started, "https://x/stopped"
// is a playlist that saved one item and didn't start two as it went off
// meanwhile, "https://x/nothing" one whose only item tried failed before
// it went off, and any other link becomes a new Track named after it.
type downloader struct {
	mu    sync.Mutex
	asked []int64
	perms []access.Set
	// off turns the downloading links Feature switch off.
	off atomic.Bool
	// items is how many items the playlist has; hold, if set, lets each be
	// saved, and saving, if set, hears of each as it starts.
	items  int
	hold   chan struct{}
	saving chan int
	// jobs are the bot's Link jobs.
	jobs *linkjobs.Jobs
	// bounded records that an item was saved on a context with a
	// deadline.
	bounded atomic.Bool
}

func (d *downloader) featureOn(_ context.Context, id feature.ID) (bool, error) {
	return id != feature.Downloads || !d.off.Load(), nil
}

func (d *downloader) Look(_ context.Context, link string, user int64, perms access.Set) (downloads.Result, *downloads.Listing, error) {
	d.mu.Lock()
	d.asked = append(d.asked, user)
	d.perms = append(d.perms, perms)
	d.mu.Unlock()
	blob := strings.Repeat("ab", 32)
	switch link {
	case "https://x/none":
		return downloads.Result{}, nil, egress.ErrNoEgress
	case "https://x/off":
		return downloads.Result{}, nil, downloads.ErrOff
	case "https://x/stopped":
		return downloads.Result{
			Playlist: &store.Playlist{ID: 9, Name: "Road trip", Length: 1}, Added: 1, Stopped: 2,
			Tracks: []store.Track{{ID: 50, Blob: blob, TrackMeta: store.TrackMeta{Title: "Item 0"}}},
		}, nil, nil
	case "https://x/nothing":
		return downloads.Result{Failed: 1, Stopped: 2}, nil, nil
	case "https://x/old":
		return downloads.Result{Tracks: []store.Track{{ID: 41, Blob: blob, TrackMeta: store.TrackMeta{Title: "Old", Artist: "Band"}}}}, nil, nil
	case "https://x/playlist":
		// Saved once the Link job carries on.
		l := &downloads.Listing{Name: "Road trip", Items: d.items, Count: d.items}
		for i := range d.items {
			l.Entries = append(l.Entries, downloads.Entry{Link: fmt.Sprintf("https://x/playlist/%d", i), Title: fmt.Sprintf("Item %d", i)})
		}
		return downloads.Result{}, l, nil
	}
	title := strings.TrimPrefix(link, "https://x/")
	return downloads.Result{Tracks: []store.Track{{ID: 42, Blob: blob, TrackMeta: store.TrackMeta{Title: title}}}, Added: 1, List: listOf(link)}, nil, nil
}

func (d *downloader) BeginPlaylist(_ context.Context, l *downloads.Listing, _ int64) (*downloads.PlaylistSave, error) {
	return &downloads.PlaylistSave{Playlist: store.Playlist{ID: 9, Name: l.Name}}, nil
}

// SaveItem saves the playlist's items, but item 1, which fails, each once the
// test lets it if hold is set.
func (d *downloader) SaveItem(ctx context.Context, _ *downloads.PlaylistSave, i int) (store.Track, bool, error) {
	if _, ok := ctx.Deadline(); ok {
		d.bounded.Store(true)
	}
	if d.saving != nil {
		d.saving <- i
	}
	if d.hold != nil {
		select {
		case <-d.hold:
		case <-ctx.Done():
			return store.Track{}, false, ctx.Err()
		}
	}
	if i == 1 {
		return store.Track{}, false, errors.New("Video unavailable")
	}
	return store.Track{ID: int64(50 + i), Blob: strings.Repeat("ab", 32), TrackMeta: store.TrackMeta{Title: fmt.Sprintf("Item %d", i)}}, true, nil
}

// newDownloadBot returns a bot with the download commands, on which the
// User bob, linked to bobTS, holds perms Host-wide.
func newDownloadBot(t *testing.T, perms ...access.Permission) (*bot, *player, *downloader) {
	t.Helper()
	b, p := newDJ(t)
	ctx := t.Context()
	bob, err := b.db.CreateUser(ctx, "bob", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.db.LinkVoiceIdentity(ctx, bob.ID, voice.TeamSpeak3.IdentityKey("", bobTS.UID), now); err != nil {
		t.Fatal(err)
	}
	role, err := b.db.CreateRole(ctx, "Bob's", perms, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.db.CreateGrant(ctx, access.Grant{Role: role.ID, Subject: access.Subject{Kind: access.SubjectUser, User: bob.ID}}, now); err != nil {
		t.Fatal(err)
	}
	d := &downloader{items: 3}
	d.jobs = linkjobs.New(linkjobs.Options{Saves: d})
	b.r = chat.New(chat.Options{
		Store:     b.db,
		SourceURL: sourceURL,
		Player:    p,
		TrackPath: func(blob string) (string, error) { return "/blobs/" + blob, nil },
		Jobs:      d.jobs,
		Features:  d.featureOn,
		LinkWait:  time.Second,
	})
	return b, p, d
}

var downloadPerms = []access.Permission{access.DownloadToLibrary, access.PlaybackControl}

func TestYTSavesALinkToTheLibraryAndPlaysItNow(t *testing.T) {
	for _, cmd := range []string{"!yt", "!ytdl"} {
		b, p, d := newDownloadBot(t, downloadPerms...)
		got := b.say(bobTS, cmd+" https://x/song")
		if p.playing == nil || p.playing.ID != 42 || p.playing.Stream || p.playing.Path != "/blobs/"+strings.Repeat("ab", 32) {
			t.Fatalf("%s: playing %+v, want the Library Track", cmd, p.playing)
		}
		if !strings.Contains(got, "Saved song to the Library") || !strings.Contains(got, "playing it now") {
			t.Errorf("%s = %q", cmd, got)
		}
		if len(d.asked) != 1 || d.asked[0] == 0 || d.asked[0] == b.owner.ID {
			t.Errorf("%s: asked for %v, want bob", cmd, d.asked)
		}
	}
}

// The Downloader decides with the sender's Permissions whether a playlist
// link may become a Playlist or refresh one.
func TestYTSavesWithTheSendersPermissions(t *testing.T) {
	b, _, d := newDownloadBot(t, access.DownloadToLibrary, access.PlaybackControl, access.PlaylistsCreate)
	b.say(bobTS, "!yt https://x/playlist")
	if len(d.perms) != 1 || !d.perms[0].Has(access.PlaylistsCreate) || d.perms[0].Has(access.PlaylistsEditAny) {
		t.Errorf("perms = %+v, want bob's", d.perms)
	}
}

func TestQYTSavesALinkAndQueuesIt(t *testing.T) {
	for _, cmd := range []string{"!qyt", "!qytdl"} {
		b, p, _ := newDownloadBot(t, downloadPerms...)
		b.say(bobTS, "!q blue monday")
		got := b.say(bobTS, cmd+" [URL]https://x/song[/URL]")
		if p.playing.Title != "Blue Monday" || len(p.queue) != 1 || p.queue[0].Track.ID != 42 || p.queue[0].By != "bob" {
			t.Fatalf("%s: playing %+v, queue %+v; want the Track queued as bob's", cmd, p.playing, p.queue)
		}
		if !strings.Contains(got, "position 1") {
			t.Errorf("%s = %q, want its position", cmd, got)
		}
	}
}

func TestYTWithALinkInTheLibrarySaysSoAndPlaysThatTrack(t *testing.T) {
	b, p, _ := newDownloadBot(t, downloadPerms...)
	got := b.say(bobTS, "!yt https://x/old")
	if p.playing == nil || p.playing.ID != 41 {
		t.Fatalf("playing %+v, want the Track already there", p.playing)
	}
	if !strings.Contains(got, "Band – Old is in the Library already") {
		t.Errorf("!yt = %q", got)
	}
}

func TestYTWithAPlaylistQueuesItsItemsAsPendingAndSaysWhatWasSaved(t *testing.T) {
	b, p, _ := newDownloadBot(t, downloadPerms...)
	b.say(bobTS, "!q blue monday")
	b.say(bobTS, "!q ceremony")
	got := b.say(bobTS, "!yt https://x/playlist")
	if p.playing.Title != "Item 0" || p.playing.Pending == 0 {
		t.Fatalf("playing %+v, want the first item, pending", p.playing)
	}
	var titles []string
	for _, it := range p.queue {
		titles = append(titles, it.Track.Title)
	}
	if strings.Join(titles, ",") != "Item 1,Item 2,Ceremony" {
		t.Errorf("queue = %v, want the playlist's items next", titles)
	}
	const want = "Saved the Playlist Road trip (#9): 2 new Tracks in the Library, 1 item couldn't be downloaded."
	if got != want {
		t.Errorf("!yt = %q, want %q", got, want)
	}
}

func TestASlowPlaylistSaveSaysHowFarItGotAtMostEachQuarter(t *testing.T) {
	b, p, d := newDownloadBot(t, downloadPerms...)
	d.items, d.hold = 8, make(chan struct{})
	lt := newLater()
	b.r = chat.New(chat.Options{
		Store: b.db, SourceURL: sourceURL, Player: p,
		TrackPath: func(blob string) (string, error) { return "/blobs/" + blob, nil },
		Jobs:      linkjobs.New(linkjobs.Options{Saves: d}),
		Features:  d.featureOn, Later: lt.send, LinkWait: 50 * time.Millisecond,
	})
	if got := b.say(bobTS, "!qyt https://x/playlist"); got != "" {
		t.Errorf("!qyt = %q, want nothing more than the phases as they come", got)
	}
	for range 8 {
		d.hold <- struct{}{}
	}
	var said []string
	for {
		s := lt.next(t)
		said = append(said, s)
		if strings.HasPrefix(s, "Bob: Saved") {
			break
		}
	}
	want := []string{
		"Bob: Saving Road trip: 2 of 8 …",
		"Bob: Saving Road trip: 4 of 8 …",
		"Bob: Saving Road trip: 6 of 8 …",
		"Bob: Saved the Playlist Road trip (#9): 7 new Tracks in the Library, 1 item couldn't be downloaded.",
	}
	if !slices.Equal(said, want) {
		t.Errorf("said %q, want %q", said, want)
	}
}

func TestDownloadCommandsNeedDownloadToLibraryAndControl(t *testing.T) {
	for _, perms := range [][]access.Permission{{access.DownloadToLibrary}, {access.PlaybackControl}, {access.StreamFromLinks, access.PlaybackControl}} {
		b, p, d := newDownloadBot(t, perms...)
		for _, cmd := range []string{"!yt https://x/song", "!qyt https://x/song", "!ytdl https://x/song", "!qytdl https://x/song"} {
			if got := b.say(bobTS, cmd); !strings.Contains(got, "may not use") {
				t.Errorf("with %v, %s = %q, want a refusal", perms, cmd, got)
			}
		}
		if p.playing != nil || len(d.asked) != 0 {
			t.Errorf("with %v, playing %+v after %d downloads", perms, p.playing, len(d.asked))
		}
		if help := b.say(bobTS, "!help"); strings.Contains(help, "!yt ") || strings.Contains(help, "!qyt ") {
			t.Errorf("with %v, !help lists the download commands: %q", perms, help)
		}
	}
	b, _, _ := newDownloadBot(t, downloadPerms...)
	if help := b.say(bobTS, "!help"); !strings.Contains(help, "!yt") || !strings.Contains(help, "!qyt") {
		t.Errorf("!help = %q, want the download commands", help)
	}
}

func TestGuestsCantDownloadLinks(t *testing.T) {
	b, p, d := newDownloadBot(t, downloadPerms...)
	// The Owner's grants don't reach a stranger; a Guest has neither
	// Permission and never reaches the Downloader.
	if got := b.say(stranger, "!yt https://x/song"); p.playing != nil || len(d.asked) != 0 {
		t.Errorf("a Guest's !yt = %q, playing %+v", got, p.playing)
	}
}

func TestARefusedDownloadSaysWhy(t *testing.T) {
	b, p, _ := newDownloadBot(t, downloadPerms...)
	if got := b.say(bobTS, "!yt https://x/none"); !strings.Contains(got, "no egress available to you") || p.playing != nil {
		t.Errorf("!yt = %q, playing %+v", got, p.playing)
	}
	if got := b.say(bobTS, "!yt"); !strings.Contains(got, "!yt <link>") {
		t.Errorf("!yt alone = %q, want how to use it", got)
	}
}

const downloadsOff = "An Owner turned off downloading links in Host settings."

func TestWithDownloadingLinksOffYTRepliesWhyForOwnersToo(t *testing.T) {
	b, p, d := newDownloadBot(t, downloadPerms...)
	if _, err := b.db.LinkVoiceIdentity(t.Context(), b.owner.ID, voice.TeamSpeak3.IdentityKey("", aliceTS.UID), now); err != nil {
		t.Fatal(err)
	}
	d.off.Store(true)
	for _, c := range []struct {
		from voice.Speaker
		text string
	}{
		{bobTS, "!yt https://x/song"},
		{bobTS, "!qytdl https://x/song"},
		{aliceTS, "!ytdl https://x/song"},
		// The switch comes before the Permissions.
		{stranger, "!yt https://x/song"},
	} {
		if got := b.say(c.from, c.text); got != downloadsOff {
			t.Errorf("%s from %s = %q, want %q", c.text, c.from.Nickname, got, downloadsOff)
		}
	}
	if len(d.asked) != 0 || p.playing != nil {
		t.Errorf("asked %v, playing %+v; want nothing", d.asked, p.playing)
	}
	if help := b.say(bobTS, "!help"); strings.Contains(help, "!yt") {
		t.Errorf("help = %q, want no !yt while off", help)
	}
	d.off.Store(false)
	if help := b.say(bobTS, "!help"); !strings.Contains(help, "!yt") {
		t.Errorf("help = %q, want !yt back", help)
	}
}

func TestYTStoppedBySwitchingDownloadingOffSaysWhy(t *testing.T) {
	b, p, _ := newDownloadBot(t, downloadPerms...)
	got := b.say(bobTS, "!yt https://x/stopped")
	if p.playing == nil || p.playing.ID != 50 {
		t.Errorf("playing %+v, want the item saved", p.playing)
	}
	if !strings.Contains(got, "2 items weren't started: "+downloadsOff) {
		t.Errorf("!yt = %q, want the items not started and why", got)
	}
	if got := b.say(bobTS, "!yt https://x/off"); got != downloadsOff {
		t.Errorf("off before it started: !yt = %q", got)
	}
	const nothing = "Nothing was saved: 1 item couldn't be downloaded, 2 items weren't started: " + downloadsOff
	if got := b.say(bobTS, "!yt https://x/nothing"); got != nothing {
		t.Errorf("nothing saved: !yt = %q, want %q", got, nothing)
	}
}

func TestYTOfAPlaylistStoppedBySwitchingDownloadingOffSaysWhy(t *testing.T) {
	b, _, d := newDownloadBot(t, downloadPerms...)
	d.hold, d.saving = make(chan struct{}), make(chan int, 3)
	go func() {
		<-d.saving // Item 0 downloads.
		d.off.Store(true)
		d.jobs.StopSaves()
	}()
	const want = "Nothing of the Playlist Road trip (#9) was saved: 3 items weren't started: " + downloadsOff
	if got := b.say(bobTS, "!yt https://x/playlist"); got != want {
		t.Errorf("!yt = %q, want %q", got, want)
	}
}

func TestYTSavesAPlaylistWithoutATimeout(t *testing.T) {
	b, _, d := newDownloadBot(t, downloadPerms...)
	b.say(bobTS, "!yt https://x/playlist")
	if d.bounded.Load() {
		t.Error("the save ran on a context with a deadline, want it to run as long as it takes")
	}
}
