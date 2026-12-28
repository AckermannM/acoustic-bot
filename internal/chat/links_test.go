package chat_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/chat"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/streams"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// linker is a fake Streamer: "https://x/playlist" is a playlist of three,
// "https://x/none" is refused as no Egress would take it, and any other
// link is one Stream named after it. It says which phase it is in, as
// the Streamer does: reading, then fetching the first item. Like the
// Streamer, it stops at the playlist until the Link job carries on.
type linker struct {
	mu sync.Mutex
	// asked are the Users who asked, in order.
	asked []int64
	// script, if set, runs first, as a slow Router and yt-dlp would.
	script func(ctx context.Context)
	// resolving, if set, runs while a link is looked up.
	resolving func()
}

func (l *linker) Look(ctx context.Context, link string, user int64) (streams.Found, error) {
	l.mu.Lock()
	l.asked = append(l.asked, user)
	script, resolving := l.script, l.resolving
	l.mu.Unlock()
	if script != nil {
		script(ctx)
	}
	progress.Tell(ctx, progress.Report{Phase: progress.Reading})
	if resolving != nil {
		resolving()
	}
	switch link {
	case "https://x/none":
		return streams.Found{}, egress.ErrNoEgress
	case "https://x/playlist":
		progress.Tell(ctx, progress.Report{Phase: progress.Reading, Name: "Road trip", Items: 3})
		l := &streams.Listing{Name: "Road trip", Items: 3}
		for i := range 3 {
			l.Tracks = append(l.Tracks, instance.Track{Stream: true, URL: fmt.Sprintf("https://x/%d", i), Title: fmt.Sprintf("Item %d", i), Requester: user})
		}
		return streams.Found{Listing: l}, nil
	}
	out := []instance.Track{{Stream: true, URL: link, Title: strings.TrimPrefix(link, "https://x/"), Requester: user}}
	progress.Tell(ctx, progress.Report{Phase: progress.Fetching, Item: out[0].Title})
	return streams.Found{Tracks: out, List: listOf(link)}, nil
}

func (l *linker) Start(ctx context.Context, list *streams.Listing) ([]instance.Track, error) {
	progress.Tell(ctx, progress.Report{Phase: progress.Fetching, Item: list.Tracks[0].Title})
	return list.Tracks, nil
}

// later records what was said after a command returned.
type later struct {
	mu      sync.Mutex
	answers []string
	got     chan string
}

func newLater() *later { return &later{got: make(chan string, 100)} }

func (l *later) send(_ context.Context, _ int64, m voice.Message, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	said := m.From.Nickname + ": " + text
	l.answers = append(l.answers, said)
	l.got <- said
}

// next waits for the next thing said.
func (l *later) next(t *testing.T) string {
	t.Helper()
	select {
	case s := <-l.got:
		return s
	case <-time.After(10 * time.Second):
		t.Fatalf("nothing more was said after %q", l.all())
		return ""
	}
}

// all is everything said so far.
func (l *later) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.answers)
}

var bobTS = voice.Speaker{ID: "7", UID: "uid-bob=", Nickname: "Bob"}

// newLinkBot returns a bot with the link commands, on which the User bob,
// linked to bobTS, holds perms on the Instance, as do the Guests.
func newLinkBot(t *testing.T, perms ...access.Permission) (*bot, *player, *linker, *later) {
	t.Helper()
	b, p := newDJ(t, perms...)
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
	if _, err := b.db.CreateGrant(ctx, access.Grant{Role: role.ID, Subject: access.Subject{Kind: access.SubjectUser, User: bob.ID}, Instance: b.in.ID}, now); err != nil {
		t.Fatal(err)
	}
	l := &linker{}
	lt := newLater()
	b.r = chat.New(chat.Options{
		Store:     b.db,
		SourceURL: sourceURL,
		Player:    p,
		TrackPath: func(blob string) (string, error) { return "/blobs/" + blob, nil },
		Jobs:      linkjobs.New(linkjobs.Options{Streams: l}),
		Later:     lt.send,
		LinkWait:  time.Second,
		Features:  feature.New(b.db, feature.Overrides{}).On,
	})
	return b, p, l, lt
}

var both = []access.Permission{access.StreamFromLinks, access.PlaybackControl}

func TestYTStreamPlaysALinkNowAsTheRequestersStream(t *testing.T) {
	b, p, l, lt := newLinkBot(t, both...)
	b.say(bobTS, "!q blue monday")

	got := b.say(bobTS, "!ytstream https://x/song")
	if p.playing == nil || !p.playing.Stream || p.playing.URL != "https://x/song" {
		t.Fatalf("playing %+v, want the Stream", p.playing)
	}
	if !strings.Contains(got, "Playing song") {
		t.Errorf("!ytstream = %q", got)
	}
	// It was quick, so nothing was said about reading or fetching it.
	if said := lt.all(); len(said) != 0 {
		t.Errorf("said %q besides the answer, want nothing", said)
	}
	if len(l.asked) != 1 || l.asked[0] == 0 || l.asked[0] == b.owner.ID {
		t.Errorf("asked for %v, want bob", l.asked)
	}
	if len(p.queue) != 0 {
		t.Errorf("queue = %+v, want the Queue untouched", p.queue)
	}
}

func TestWithStreamingOffTheLinkCommandsSayWhyEvenToAnOwner(t *testing.T) {
	b, p, l, _ := newLinkBot(t)
	b.link(aliceTS)
	if err := feature.New(b.db, feature.Overrides{}).Set(t.Context(), feature.Streaming, false); err != nil {
		t.Fatal(err)
	}
	const want = "An Owner turned off streaming links in Host settings."
	for _, cmd := range []string{"!ytstream https://x/song", "!qytstream https://x/song"} {
		if got := b.say(aliceTS, cmd); got != want {
			t.Errorf("Owner sends %s: %q, want %q", cmd, got, want)
		}
	}
	// The switch comes before the Permission.
	if got := b.say(bobTS, "!ytstream https://x/song"); got != want {
		t.Errorf("bob without the Permissions: %q, want %q", got, want)
	}
	if p.playing != nil || len(p.queue) != 0 || len(l.asked) != 0 {
		t.Errorf("playing %+v, queue %+v, asked %v; want nothing", p.playing, p.queue, l.asked)
	}
	if got := b.say(aliceTS, "!help"); strings.Contains(got, "ytstream") {
		t.Errorf("!help = %q, want no link commands while off", got)
	}
}

func TestWithStreamingForcedOffTheLinkCommandsNameTheVariable(t *testing.T) {
	b, p, l, _ := newLinkBot(t, both...)
	forced := feature.Overrides{feature.Streaming: feature.ForcedOff}
	b.r = chat.New(chat.Options{
		Store:     b.db,
		SourceURL: sourceURL,
		Player:    p,
		TrackPath: func(blob string) (string, error) { return "/blobs/" + blob, nil },
		Jobs:      linkjobs.New(linkjobs.Options{Streams: l}),
		LinkWait:  time.Second,
		Features:  feature.New(b.db, forced).On,
		Forced:    forced,
	})
	const want = "ACOUSTIC_BOT_STREAMING_ENABLED turns off streaming links on this Host."
	if got := b.say(bobTS, "!ytstream https://x/song"); got != want {
		t.Errorf("!ytstream = %q, want %q", got, want)
	}
}

func TestALinkLookedUpWhileStreamingIsSwitchedOffIsNotQueued(t *testing.T) {
	b, p, l, _ := newLinkBot(t, both...)
	b.say(bobTS, "!q blue monday")
	l.resolving = func() {
		if err := feature.New(b.db, feature.Overrides{}).Set(t.Context(), feature.Streaming, false); err != nil {
			t.Error(err)
		}
	}
	const want = "An Owner turned off streaming links in Host settings."
	if got := b.say(bobTS, "!qytstream https://x/playlist"); got != want {
		t.Errorf("!qytstream = %q, want %q", got, want)
	}
	if len(p.queue) != 0 {
		t.Errorf("queue = %+v, want no Streams", p.queue)
	}
}

func TestQYTStreamQueuesALink(t *testing.T) {
	b, p, _, _ := newLinkBot(t, both...)
	b.say(bobTS, "!q blue monday")

	got := b.say(bobTS, "!qytstream https://x/song")
	if p.playing.Title != "Blue Monday" || len(p.queue) != 1 || !p.queue[0].Track.Stream || p.queue[0].By != "bob" {
		t.Fatalf("playing %+v, queue %+v; want the Stream queued as bob's", p.playing, p.queue)
	}
	if !strings.Contains(got, "position 1") {
		t.Errorf("!qytstream = %q, want its position", got)
	}
}

func TestTeamSpeaksLinkMarkupIsTakenOff(t *testing.T) {
	b, p, _, _ := newLinkBot(t, both...)
	b.say(bobTS, "!ytstream [URL]https://x/song[/URL]")
	if p.playing == nil || p.playing.URL != "https://x/song" {
		t.Errorf("playing %+v, want the link without its markup", p.playing)
	}
}

func TestYTStreamWithAPlaylistQueuesItsItemsAfterTheFirst(t *testing.T) {
	b, p, _, _ := newLinkBot(t, both...)
	b.say(bobTS, "!q blue monday")
	b.say(bobTS, "!q ceremony")

	got := b.say(bobTS, "!ytstream https://x/playlist")
	if p.playing.Title != "Item 0" {
		t.Fatalf("playing %+v, want the first item", p.playing)
	}
	var titles []string
	for _, it := range p.queue {
		titles = append(titles, it.Track.Title)
	}
	if strings.Join(titles, ",") != "Item 1,Item 2,Ceremony" {
		t.Errorf("queue = %v, want the playlist's items next", titles)
	}
	if !strings.Contains(got, "2 more") {
		t.Errorf("!ytstream = %q", got)
	}

	b.say(bobTS, "!qytstream https://x/playlist")
	if n := len(p.queue); n != 6 || p.queue[3].Track.Title != "Item 0" || p.queue[5].Track.Title != "Item 2" {
		t.Errorf("queue = %+v, want the playlist at the end", p.queue)
	}
}

func TestLinkCommandsNeedStreamFromLinksAndControl(t *testing.T) {
	for _, perms := range [][]access.Permission{{access.StreamFromLinks}, {access.PlaybackControl}} {
		b, p, l, _ := newLinkBot(t, perms...)
		for _, cmd := range []string{"!ytstream https://x/song", "!qytstream https://x/song"} {
			if got := b.say(bobTS, cmd); !strings.Contains(got, "may not use") {
				t.Errorf("with %v, %s = %q, want a refusal", perms, cmd, got)
			}
		}
		if p.playing != nil || len(l.asked) != 0 {
			t.Errorf("with %v, playing %+v after %d lookups", perms, p.playing, len(l.asked))
		}
		if help := b.say(bobTS, "!help"); strings.Contains(help, "ytstream") {
			t.Errorf("with %v, !help lists the link commands: %q", perms, help)
		}
	}
	b, _, _, _ := newLinkBot(t, both...)
	if help := b.say(bobTS, "!help"); !strings.Contains(help, "!ytstream") || !strings.Contains(help, "!qytstream") {
		t.Errorf("!help = %q, want the link commands", help)
	}
}

func TestGuestsAndUnlinkedVoiceIdentitiesCantStreamLinks(t *testing.T) {
	// The Guests hold both Permissions here; still, only Users start
	// yt-dlp jobs.
	b, p, l, _ := newLinkBot(t, both...)
	got := b.say(stranger, "!ytstream https://x/song")
	if !strings.Contains(got, "link your Voice identity") || p.playing != nil || len(l.asked) != 0 {
		t.Errorf("a Guest's !ytstream = %q, playing %+v, %d lookups", got, p.playing, len(l.asked))
	}
}

func TestARefusedLinkSaysWhy(t *testing.T) {
	b, p, _, _ := newLinkBot(t, both...)
	if got := b.say(bobTS, "!ytstream https://x/none"); !strings.Contains(got, "no egress available to you") || p.playing != nil {
		t.Errorf("!ytstream = %q, playing %+v", got, p.playing)
	}
	if got := b.say(bobTS, "!ytstream"); !strings.Contains(got, "!ytstream <link>") && !strings.Contains(got, "link") {
		t.Errorf("!ytstream alone = %q, want how to use it", got)
	}
}

// slowBot is a link bot whose answers come later after 50 ms.
func slowBot(t *testing.T) (*bot, *player, *linker, *later) {
	t.Helper()
	b, p, l, lt := newLinkBot(t, both...)
	b.r = chat.New(chat.Options{
		Store: b.db, SourceURL: sourceURL, Player: p,
		TrackPath: func(blob string) (string, error) { return "/blobs/" + blob, nil },
		Jobs:      linkjobs.New(linkjobs.Options{Streams: l}), Later: lt.send, LinkWait: 50 * time.Millisecond,
	})
	return b, p, l, lt
}

func TestASlowLinkSaysWhyOncePerPhaseThenAnswers(t *testing.T) {
	b, p, l, lt := slowBot(t)
	online := make(chan struct{})
	l.script = func(ctx context.Context) {
		progress.Tell(ctx, progress.Report{Phase: progress.WaitingForEgress, Egress: "Bob's PC", Wait: 10 * time.Minute})
		<-online
		// Another wait, as for a playlist's next item, isn't said again.
		progress.Tell(ctx, progress.Report{Phase: progress.WaitingForEgress, Egress: "Bob's PC", Wait: 10 * time.Minute})
	}

	got := b.say(bobTS, "!ytstream https://x/playlist")
	if want := "Waiting for your Egress Bob's PC to come online (up to 10 min) …"; got != want || p.playing != nil {
		t.Errorf("!ytstream = %q, playing %+v; want %q", got, p.playing, want)
	}
	close(online)
	want := []string{
		"Bob: Reading playlist Road trip (3 items) …",
		"Bob: Fetching Item 0 …",
		"Bob: Playing Item 0 now; 2 more from the playlist are next in the Queue.",
	}
	for range want {
		lt.next(t)
	}
	if said := lt.all(); !slices.Equal(said, want) {
		t.Errorf("said later %q, want %q", said, want)
	}
}

func TestALinkSlowToReadSaysSo(t *testing.T) {
	b, _, l, lt := slowBot(t)
	read := make(chan struct{})
	l.script = func(ctx context.Context) {
		progress.Tell(ctx, progress.Report{Phase: progress.Reading})
		<-read
	}
	if got, want := b.say(bobTS, "!ytstream https://x/song"), "Reading https://x/song …"; got != want {
		t.Errorf("!ytstream = %q, want %q", got, want)
	}
	close(read)
	want := []string{"Bob: Fetching song …", "Bob: Playing song now."}
	for range want {
		lt.next(t)
	}
	if said := lt.all(); !slices.Equal(said, want) {
		t.Errorf("said later %q, want %q", said, want)
	}
}

func TestASlowLinkThatFailsSaysWhy(t *testing.T) {
	b, _, l, lt := slowBot(t)
	online := make(chan struct{})
	l.script = func(ctx context.Context) {
		progress.Tell(ctx, progress.Report{Phase: progress.WaitingForEgress, Egress: "Bob's PC", Wait: 10 * time.Minute})
		<-online
	}
	b.say(bobTS, "!ytstream https://x/none")
	close(online)
	if got, want := lt.next(t), "Bob: Can't play that link: no egress available to you."; got != want {
		t.Errorf("said %q, want %q", got, want)
	}
}
