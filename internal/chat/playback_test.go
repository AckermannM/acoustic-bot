package chat_test

import (
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/chat"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// player is a fake chat.Player: one Instance with a Queue, no audio.
type player struct {
	playing *instance.Track
	queue   []instance.QueueItem
	volume  int
}

func (p *player) Play(_ int64, t instance.Track) error { p.playing = &t; return nil }

func (p *player) Stop(int64) error { p.playing = nil; return nil }

func (p *player) Next(int64) error {
	p.playing = nil
	if len(p.queue) > 0 {
		p.playing, p.queue = &p.queue[0].Track, p.queue[1:]
	}
	return nil
}

func (p *player) Enqueue(_ int64, it instance.QueueItem, front bool) (int, error) {
	if p.playing == nil {
		p.playing = &it.Track
		return 0, nil
	}
	if front {
		p.queue = append([]instance.QueueItem{it}, p.queue...)
		return 1, nil
	}
	p.queue = append(p.queue, it)
	return len(p.queue), nil
}

func (p *player) SetVolume(_ int64, v int) { p.volume = v }

func (p *player) Status(int64) instance.Status {
	return instance.Status{State: instance.Connected, Playing: p.playing, Queue: p.queue}
}

// newDJ returns a bot with the playback commands and two Tracks in the
// Library. Guests get the given Permissions on its Instance.
func newDJ(t *testing.T, guests ...access.Permission) (*bot, *player) {
	t.Helper()
	b := newBot(t, "!")
	ctx := t.Context()
	for _, m := range []store.TrackMeta{{Title: "Blue Monday", Artist: "New Order"}, {Title: "Ceremony", Artist: "New Order"}} {
		if _, err := b.db.CreateTrack(ctx, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", 0, m, b.owner.ID, now); err != nil {
			t.Fatal(err)
		}
	}
	p := &player{volume: 50}
	b.r = chat.New(chat.Options{
		Store:     b.db,
		SourceURL: sourceURL,
		Player:    p,
		TrackPath: func(blob string) (string, error) { return "/blobs/" + blob, nil },
	})
	if len(guests) > 0 {
		role, err := b.db.CreateRole(ctx, "Guests here", guests, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.db.CreateGrant(ctx, access.Grant{Role: role.ID, Subject: access.Subject{Kind: access.SubjectGuests}, Instance: b.in.ID}, now); err != nil {
			t.Fatal(err)
		}
	}
	return b, p
}

func TestPlayAndItsAliasPlayATrackFoundByNameOrID(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)

	got := b.say(stranger, "!play blue monday")
	if p.playing == nil || p.playing.Title != "Blue Monday" || p.playing.Path != "/blobs/0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" {
		t.Fatalf("!play: playing %+v, want Blue Monday with its audio", p.playing)
	}
	if !strings.Contains(got, "New Order – Blue Monday") {
		t.Errorf("!play = %q, want it to name the Track", got)
	}
	if b.say(stranger, "!p #2"); p.playing.Title != "Ceremony" {
		t.Errorf("!p #2: playing %+v, want Track 2", p.playing)
	}
	if got := b.say(stranger, "!p nothing like it"); !strings.Contains(got, "No Track") || p.playing.Title != "Ceremony" {
		t.Errorf("!p without a match = %q, playing %+v", got, p.playing)
	}
}

func TestQueueAppendsAndQueueNextPutsAtPositionOne(t *testing.T) {
	b, p := newDJ(t, access.QueueAdd, access.QueueAddFront)

	b.say(stranger, "!queue blue monday")
	if got := b.say(stranger, "!q ceremony"); !strings.Contains(got, "position 1") {
		t.Errorf("!q while playing = %q, want position 1", got)
	}
	b.say(stranger, "!q blue")
	if got := b.say(stranger, "!queuenext #2"); !strings.Contains(got, "position 1") {
		t.Errorf("!queuenext = %q, want position 1", got)
	}
	var titles []string
	for _, it := range p.queue {
		titles = append(titles, it.Track.Title)
		if it.By != "Stranger" || it.AddedBy != 0 {
			t.Errorf("a Guest's item = %+v, want by Stranger, no User", it)
		}
	}
	if strings.Join(titles, ",") != "Ceremony,Ceremony,Blue Monday" {
		t.Errorf("queue = %v", titles)
	}
	list := b.say(stranger, "!q")
	if !strings.Contains(list, "1. New Order – Ceremony") || !strings.Contains(list, "3. New Order – Blue Monday") {
		t.Errorf("!q = %q, want the Queue listed", list)
	}
}

func TestALinkedUsersQueueItemsAreTheirs(t *testing.T) {
	b, p := newDJ(t)
	if _, err := b.db.LinkVoiceIdentity(t.Context(), b.owner.ID, aliceTS.UID, now); err != nil {
		t.Fatal(err)
	}
	b.say(aliceTS, "!q blue")
	b.say(aliceTS, "!q blue")
	if len(p.queue) != 1 || p.queue[0].AddedBy != b.owner.ID || p.queue[0].By != "alice" {
		t.Errorf("queue = %+v, want alice's item", p.queue)
	}
}

func TestNextSkipsVolSetsTheVolumeAndPlayingSaysWhatPlays(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl, access.QueueAdd)
	b.say(stranger, "!q blue")
	b.say(stranger, "!q ceremony")

	if got := b.say(stranger, "!playing"); !strings.Contains(got, "Blue Monday") || !strings.Contains(got, "1 in the Queue") {
		t.Errorf("!playing = %q", got)
	}
	if got := b.say(stranger, "!next"); !strings.Contains(got, "Ceremony") || p.playing.Title != "Ceremony" {
		t.Errorf("!next = %q, playing %+v", got, p.playing)
	}
	if got := b.say(stranger, "!vol 30"); !strings.Contains(got, "30") || p.volume != 30 {
		t.Errorf("!vol 30 = %q, volume %d", got, p.volume)
	}
	in, err := b.db.Instance(t.Context(), b.in.ID)
	if err != nil {
		t.Fatal(err)
	}
	if in.Volume != 30 {
		t.Errorf("stored volume = %d, want 30", in.Volume)
	}
	if got := b.say(stranger, "!vol"); !strings.Contains(got, "30") {
		t.Errorf("!vol = %q, want the volume", got)
	}
	for _, bad := range []string{"!vol 101", "!vol loud"} {
		if got := b.say(stranger, bad); !strings.Contains(got, "0 to 100") || p.volume != 30 {
			t.Errorf("%s = %q, volume %d", bad, got, p.volume)
		}
	}
	b.say(stranger, "!next")
	if got := b.say(stranger, "!playing"); !strings.Contains(got, "Nothing") {
		t.Errorf("!playing after the Queue = %q, want nothing", got)
	}
}

func TestAGuestMayOnlyAskWhatIsPlaying(t *testing.T) {
	b, p := newDJ(t)
	b.say(stranger, "!play blue")
	b.say(stranger, "!q blue")
	if p.playing != nil || len(p.queue) != 0 {
		t.Fatalf("a Guest without Grants played %+v, queued %+v", p.playing, p.queue)
	}
	if got := b.say(stranger, "!playing"); !strings.Contains(got, "Nothing") {
		t.Errorf("!playing = %q", got)
	}
	help := b.say(stranger, "!help")
	if !strings.Contains(help, "!playing") || strings.Contains(help, "!next") || strings.Contains(help, "!queue") {
		t.Errorf("help = %q, want !playing only of the playback commands", help)
	}
	if got := b.r.Handle(t.Context(), b.in.ID, voice.Message{Text: "!next", From: stranger}); !strings.Contains(got, "may not") {
		t.Errorf("a Guest's !next in the channel = %q, want a refusal", got)
	}
}

func TestSearchListsMatchingTracksToQueueByID(t *testing.T) {
	b, p := newDJ(t, access.QueueAdd)

	got := b.say(stranger, "!search new order")
	if !strings.Contains(got, "#1 New Order – Blue Monday") || !strings.Contains(got, "#2 New Order – Ceremony") {
		t.Errorf("!search = %q, want both Tracks with their IDs", got)
	}
	if !strings.Contains(got, "!q #") {
		t.Errorf("!search = %q, want it to say how to queue a result", got)
	}
	if got := b.say(stranger, "!search order monday"); strings.Contains(got, "Ceremony") || !strings.Contains(got, "Blue Monday") {
		t.Errorf("!search with two words = %q, want only Blue Monday", got)
	}
	if got := b.say(stranger, "!search polka"); !strings.Contains(got, "No Track") {
		t.Errorf("!search without results = %q", got)
	}
	if got := b.say(stranger, "!search"); !strings.Contains(got, "!search") {
		t.Errorf("!search without words = %q, want its usage", got)
	}

	// A result is queued by its ID.
	b.say(stranger, "!q #2")
	if p.playing == nil || p.playing.Title != "Ceremony" {
		t.Errorf("after !q #2: playing %+v, want Ceremony", p.playing)
	}
}

func TestSearchNeedsToSeeTheLibraryOrQueue(t *testing.T) {
	b, _ := newDJ(t, access.PlaybackControl)
	if got := b.say(stranger, "!search order"); !strings.Contains(got, "may not") {
		t.Errorf("!search without queue add or library view = %q, want a refusal", got)
	}
}
