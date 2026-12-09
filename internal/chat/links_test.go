package chat_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/chat"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// linker is a fake chat.Links: "https://x/mix" is a playlist of three,
// "https://x/none" is refused as no Egress would take it, and any other
// link is one Stream named after it.
type linker struct {
	mu sync.Mutex
	// asked are the Users who asked, in order.
	asked []int64
	// wait, if set, holds every answer until it closes.
	wait chan struct{}
	// resolving, if set, runs while a link is looked up.
	resolving func()
}

func (l *linker) Resolve(_ context.Context, link string, user int64) ([]instance.Track, error) {
	l.mu.Lock()
	l.asked = append(l.asked, user)
	wait, resolving := l.wait, l.resolving
	l.mu.Unlock()
	if wait != nil {
		<-wait
	}
	if resolving != nil {
		resolving()
	}
	switch link {
	case "https://x/none":
		return nil, egress.ErrNoEgress
	case "https://x/mix":
		var out []instance.Track
		for i := range 3 {
			out = append(out, instance.Track{Stream: true, URL: fmt.Sprintf("https://x/%d", i), Title: fmt.Sprintf("Item %d", i), Requester: user})
		}
		return out, nil
	}
	return []instance.Track{{Stream: true, URL: link, Title: strings.TrimPrefix(link, "https://x/"), Requester: user}}, nil
}

// later records the answers that came after their command.
type later struct {
	mu      sync.Mutex
	answers []string
	got     chan struct{}
}

func (l *later) send(_ context.Context, _ int64, m voice.Message, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.answers = append(l.answers, m.From.Nickname+": "+text)
	close(l.got)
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
	if _, err := b.db.LinkVoiceIdentity(ctx, bob.ID, bobTS.UID, now); err != nil {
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
	lt := &later{got: make(chan struct{})}
	b.r = chat.New(chat.Options{
		Store:     b.db,
		SourceURL: sourceURL,
		Player:    p,
		TrackPath: func(blob string) (string, error) { return "/blobs/" + blob, nil },
		Links:     l,
		Later:     lt.send,
		LinkWait:  time.Second,
		Features:  feature.New(b.db, feature.Overrides{}).On,
	})
	return b, p, l, lt
}

var both = []access.Permission{access.StreamFromLinks, access.PlaybackControl}

func TestYTStreamPlaysALinkNowAsTheRequestersStream(t *testing.T) {
	b, p, l, _ := newLinkBot(t, both...)
	b.say(bobTS, "!q blue monday")

	got := b.say(bobTS, "!ytstream https://x/song")
	if p.playing == nil || !p.playing.Stream || p.playing.URL != "https://x/song" {
		t.Fatalf("playing %+v, want the Stream", p.playing)
	}
	if !strings.Contains(got, "Playing song") {
		t.Errorf("!ytstream = %q", got)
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
		Links:     l,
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
	if got := b.say(bobTS, "!qytstream https://x/mix"); got != want {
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

	got := b.say(bobTS, "!ytstream https://x/mix")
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

	b.say(bobTS, "!qytstream https://x/mix")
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

func TestASlowLinkIsAnsweredWhenItPlays(t *testing.T) {
	b, p, l, lt := newLinkBot(t, both...)
	l.wait = make(chan struct{})

	b.r = chat.New(chat.Options{
		Store: b.db, SourceURL: sourceURL, Player: p,
		TrackPath: func(blob string) (string, error) { return "/blobs/" + blob, nil },
		Links:     l, Later: lt.send, LinkWait: time.Millisecond,
	})
	got := b.say(bobTS, "!ytstream https://x/song")
	if !strings.Contains(got, "https://x/song") || p.playing != nil {
		t.Errorf("!ytstream = %q, playing %+v; want word that it is on its way", got, p.playing)
	}
	close(l.wait)
	select {
	case <-lt.got:
	case <-time.After(10 * time.Second):
		t.Fatal("no answer came")
	}
	lt.mu.Lock()
	defer lt.mu.Unlock()
	if len(lt.answers) != 1 || !strings.HasPrefix(lt.answers[0], "Bob: Playing song") {
		t.Errorf("later answers = %q, want one to Bob", lt.answers)
	}
}
