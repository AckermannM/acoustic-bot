package chat_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/chat"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// player is a fake chat.Player: one Instance with a Queue, no audio.
type player struct {
	playing  *instance.Track
	queue    []instance.QueueItem
	volume   int
	playlist *instance.Playlist
	repeat   store.RepeatMode
	shuffle  bool
	// history holds the Tracks next skipped; previousBy who went back
	// last.
	history    []instance.Track
	previousBy instance.Adder
	paused     bool
	position   time.Duration
	// joined is the client !join moved the Instance to; joinErr fails it.
	joined  string
	joinErr error
}

func (p *player) Join(_ context.Context, _ int64, clientID string) error {
	if p.joinErr != nil {
		return p.joinErr
	}
	p.joined = clientID
	return nil
}

func (p *player) Previous(_ int64, by instance.Adder) error {
	if p.playing == nil && len(p.history) == 0 {
		return instance.ErrNothingBefore
	}
	p.previousBy, p.paused = by, false
	if n := len(p.history); n > 0 {
		if p.playing != nil {
			p.queue = append([]instance.QueueItem{{Track: *p.playing, Adder: by}}, p.queue...)
		}
		p.playing, p.history = &p.history[n-1], p.history[:n-1]
	}
	return nil
}

func (p *player) Pause(int64) error {
	if p.playing == nil {
		return instance.ErrNothingPlaying
	}
	p.paused = true
	return nil
}

func (p *player) Resume(int64) error {
	if !p.paused {
		return instance.ErrNotPaused
	}
	p.paused = false
	return nil
}

func (p *player) PlayPlaylist(_ int64, pl instance.Playlist) error {
	if len(pl.Tracks) == 0 {
		return instance.ErrEmptyPlaylist
	}
	p.playlist, p.playing = &pl, &pl.Tracks[0]
	return nil
}

func (p *player) SetRepeat(_ int64, mode store.RepeatMode) { p.repeat = mode }

func (p *player) SetShuffle(_ int64, on bool) { p.shuffle = on }

func (p *player) Play(_ int64, t instance.Track) error { p.playing, p.paused = &t, false; return nil }

func (p *player) Stop(int64) error { p.playing, p.paused = nil, false; return nil }

func (p *player) Next(int64) error {
	if p.playing != nil {
		p.history = append(p.history, *p.playing)
	}
	p.playing, p.paused = nil, false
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

func (p *player) ClearQueue(int64) (int, error) {
	n := len(p.queue)
	p.queue = nil
	return n, nil
}

func (p *player) SetVolume(_ int64, v int) { p.volume = v }

func (p *player) SeekTo(id int64, pos time.Duration) error {
	switch {
	case p.playing == nil:
		return instance.ErrNothingPlaying
	case p.playing.Live:
		return instance.ErrNotSeekable
	}
	p.position = max(pos, 0)
	return nil
}

func (p *player) SeekBy(id int64, d time.Duration) error {
	return p.SeekTo(id, p.position+d)
}

func (p *player) Status(int64) instance.Status {
	st := instance.Status{State: instance.Connected, Playing: p.playing, Queue: p.queue, Paused: p.paused, Repeat: p.repeat, Shuffle: p.shuffle,
		Position: p.position.Milliseconds(), PositionAt: time.Now()}
	if p.playlist != nil {
		st.Playlist = &instance.PlaylistStatus{ID: p.playlist.ID, Name: p.playlist.Name, Position: 1, Length: len(p.playlist.Tracks)}
	}
	return st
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
	b, p := newDJ(t, access.PlaybackControl)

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
	if _, err := b.db.LinkVoiceIdentity(t.Context(), b.owner.ID, voice.TeamSpeak3.IdentityKey("", aliceTS.UID), now); err != nil {
		t.Fatal(err)
	}
	b.say(aliceTS, "!q blue")
	b.say(aliceTS, "!q blue")
	if len(p.queue) != 1 || p.queue[0].AddedBy != b.owner.ID || p.queue[0].By != "alice" {
		t.Errorf("queue = %+v, want alice's item", p.queue)
	}
}

func TestNextSkipsVolSetsTheVolumeAndPlayingSaysWhatPlays(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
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
	b, p := newDJ(t, access.PlaybackControl)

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

// addTracks adds Tracks to b's Library, titles with artists.
func (b *bot) addTracks(titleArtist ...string) {
	b.t.Helper()
	for i := 0; i+1 < len(titleArtist); i += 2 {
		m := store.TrackMeta{Title: titleArtist[i], Artist: titleArtist[i+1]}
		if _, err := b.db.CreateTrack(b.t.Context(), "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", 0, m, b.owner.ID, now); err != nil {
			b.t.Fatal(err)
		}
	}
}

// soundalikes are titles with the letters of "blado" and "blcd" in order,
// but less closely than Black Dog. Black Dog is added last, so that it
// isn't first by age.
var soundalikes = []string{
	"Bleached Doors", "Some Band",
	"Blackout Dove", "Low Cards",
	"Ballad of Dogs", "Blues Collective",
	"Blackbird Down", "The Bloodhounds",
	"Black Dog", "Led Zeppelin",
}

func TestSearchRanksFuzzilyAndListsTheBest10(t *testing.T) {
	b, _ := newDJ(t, access.PlaybackControl)
	b.addTracks(soundalikes...)
	for i := range 12 {
		b.addTracks(fmt.Sprintf("Dogma %d", i), "Blur")
	}

	got := b.say(stranger, "!search blado")
	lines := strings.Split(got, "\n")
	if len(lines) < 2 || lines[1] != "#7 Led Zeppelin – Black Dog" {
		t.Errorf("!search blado = %q, want Black Dog first", got)
	}
	if got := b.say(stranger, "!search zep dog"); !strings.Contains(got, "#7 Led Zeppelin – Black Dog") {
		t.Errorf("!search zep dog = %q, want Black Dog", got)
	}
	got = b.say(stranger, "!search dogma")
	if n := strings.Count(got, "\n#"); n != 10 || !strings.Contains(got, "and more") {
		t.Errorf("!search dogma = %q, want the best 10 of 12 and a note that there are more", got)
	}
}

func TestPlayAndQueueTakeTheBestCloseMatch(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
	b.addTracks(soundalikes...)

	got := b.say(stranger, "!play blado")
	if p.playing == nil || p.playing.Title != "Black Dog" || !strings.Contains(got, "Playing Led Zeppelin – Black Dog") {
		t.Fatalf("!play blado = %q, playing %+v; want Black Dog, named", got, p.playing)
	}
	if got := b.say(stranger, "!q blcd"); !strings.Contains(got, "Queued Led Zeppelin – Black Dog") {
		t.Errorf("!q blcd = %q, want Black Dog queued", got)
	}
	if got := b.say(stranger, "!queuenext motorhead"); !strings.Contains(got, "No Track matches") {
		t.Errorf("!queuenext without any match = %q", got)
	}
	// #ID names a Track exactly, whatever it scores.
	if got := b.say(stranger, "!queuenext #2"); !strings.Contains(got, "Queued New Order – Ceremony") {
		t.Errorf("!queuenext #2 = %q, want Ceremony queued", got)
	}
}

func TestAWeakMatchPlaysNothingAndListsTheTop3(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
	b.addTracks(soundalikes...)

	for _, cmd := range []string{"!play eoe", "!q eoe", "!queuenext eoe"} {
		got := b.say(stranger, cmd)
		if p.playing != nil || len(p.queue) != 0 {
			t.Fatalf("%s played %+v, queued %+v; want nothing", cmd, p.playing, p.queue)
		}
		if !strings.Contains(got, `No close match for "eoe"`) || strings.Count(got, "\n#") != 3 {
			t.Errorf("%s = %q, want a refusal listing 3 #IDs", cmd, got)
		}
	}
}

func TestSearchNeedsToSeeTheLibraryOrPlaybackControl(t *testing.T) {
	b, _ := newDJ(t, access.PlaySound)
	if got := b.say(stranger, "!search order"); !strings.Contains(got, "may not") {
		t.Errorf("!search without view Library or playback control = %q, want a refusal", got)
	}
}

func TestWithoutPlaybackControlNobodyQueuesOrIsToldHow(t *testing.T) {
	b, p := newDJ(t)
	ctx := t.Context()
	role, err := b.db.CreateRole(ctx, "Browsers", []access.Permission{access.LibraryView, access.PlaySound}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.db.CreateGrant(ctx, access.Grant{Role: role.ID, Subject: access.Subject{Kind: access.SubjectGuests}}, now); err != nil {
		t.Fatal(err)
	}

	got := b.say(stranger, "!search new order")
	if !strings.Contains(got, "#1 New Order – Blue Monday") {
		t.Errorf("!search with view Library = %q, want the Tracks", got)
	}
	if strings.Contains(got, "!q") {
		t.Errorf("!search without playback control = %q, want no hint to queue", got)
	}
	// Queueing while idle starts playback, which they couldn't stop.
	for _, cmd := range []string{"!q #1", "!queue blue", "!queuenext #2", "!q"} {
		if got := b.say(stranger, cmd); !strings.Contains(got, "may not") {
			t.Errorf("%s without playback control = %q, want a refusal", cmd, got)
		}
	}
	if p.playing != nil || len(p.queue) != 0 {
		t.Errorf("without playback control: playing %+v, queued %+v; want nothing", p.playing, p.queue)
	}
	if help := b.say(stranger, "!help"); strings.Contains(help, "!queue") || !strings.Contains(help, "!search") {
		t.Errorf("help = %q, want !search but no !queue", help)
	}
}

// playlists adds the Playlists Evening (Ceremony, Blue Monday) and Empty
// to b's Library.
func playlists(t *testing.T, b *bot) {
	t.Helper()
	if _, err := b.db.CreatePlaylist(t.Context(), "Evening", []int64{2, 1}, b.owner.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := b.db.CreatePlaylist(t.Context(), "Empty", nil, b.owner.ID, now); err != nil {
		t.Fatal(err)
	}
}

func TestPlaylistStartsAPlaylistByNameOrIDOrListsThem(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
	playlists(t, b)

	got := b.say(stranger, "!playlist even")
	if p.playlist == nil || p.playlist.Name != "Evening" || len(p.playlist.Tracks) != 2 || p.playlist.Tracks[0].Title != "Ceremony" {
		t.Fatalf("!playlist even: playlist %+v, want Evening with its Tracks in order", p.playlist)
	}
	if p.playlist.Tracks[0].Path == "" {
		t.Error("the Playlist's Tracks have no audio")
	}
	if !strings.Contains(got, "Evening") || !strings.Contains(got, "Ceremony") {
		t.Errorf("!playlist even = %q, want it to name the Playlist and its first Track", got)
	}
	if got := b.say(stranger, "!playlist #2"); !strings.Contains(got, "no Tracks") {
		t.Errorf("!playlist of an empty one = %q, want it refused", got)
	}
	if got := b.say(stranger, "!playlist polka"); !strings.Contains(got, "No Playlist") {
		t.Errorf("!playlist polka = %q", got)
	}
	if got := b.say(stranger, "!playlist"); !strings.Contains(got, "#1 Evening (2 Tracks)") || !strings.Contains(got, "#2 Empty") {
		t.Errorf("!playlist = %q, want the Playlists listed with IDs", got)
	}
	if got := b.say(stranger, "!playing"); !strings.Contains(got, "from the Playlist Evening") {
		t.Errorf("!playing = %q, want it to name the Playlist", got)
	}
}

func TestRepeatAndShuffleAreSetCycledAndKept(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
	stored := func() store.Instance {
		in, err := b.db.Instance(t.Context(), b.in.ID)
		if err != nil {
			t.Fatal(err)
		}
		return in
	}

	if got := b.say(stranger, "!repeat"); !strings.Contains(got, "Track") || p.repeat != store.RepeatOne || stored().Repeat != store.RepeatOne {
		t.Errorf("!repeat from off = %q, repeat %q, stored %q; want one", got, p.repeat, stored().Repeat)
	}
	if got := b.say(stranger, "!repeat"); !strings.Contains(got, "Playlist") || p.repeat != store.RepeatPlaylist || stored().Repeat != store.RepeatPlaylist {
		t.Errorf("!repeat from one = %q, repeat %q, stored %q; want Playlist", got, p.repeat, stored().Repeat)
	}
	if got := b.say(stranger, "!repeat"); !strings.Contains(got, "off") || p.repeat != store.RepeatOff {
		t.Errorf("!repeat from Playlist = %q, repeat %q; want off", got, p.repeat)
	}
	if got := b.say(stranger, "!repeat One"); !strings.Contains(got, "Track") || p.repeat != store.RepeatOne {
		t.Errorf("!repeat One = %q, repeat %q; want one", got, p.repeat)
	}
	if b.say(stranger, "!repeat playlist"); p.repeat != store.RepeatPlaylist {
		t.Errorf("!repeat playlist: repeat %q", p.repeat)
	}
	if got := b.say(stranger, "!repeat sometimes"); !strings.Contains(got, "one") || p.repeat != store.RepeatPlaylist {
		t.Errorf("!repeat sometimes = %q, repeat %q; want its usage, unchanged", got, p.repeat)
	}

	if got := b.say(stranger, "!shuffle"); !strings.Contains(got, "on") || !p.shuffle || !stored().Shuffle {
		t.Errorf("!shuffle = %q, shuffle %v, stored %v; want on", got, p.shuffle, stored().Shuffle)
	}
	if got := b.say(stranger, "!shuffle off"); !strings.Contains(got, "off") || p.shuffle {
		t.Errorf("!shuffle off = %q, shuffle %v", got, p.shuffle)
	}
}

func TestPlaylistRepeatAndShuffleNeedPlaybackControl(t *testing.T) {
	b, p := newDJ(t, access.PlaySound)
	playlists(t, b)
	for _, cmd := range []string{"!playlist evening", "!repeat", "!shuffle"} {
		if got := b.say(stranger, cmd); !strings.Contains(got, "may not") {
			t.Errorf("%s without playback control = %q, want a refusal", cmd, got)
		}
	}
	if p.playlist != nil || p.repeat != "" || p.shuffle {
		t.Errorf("player changed: %+v", p)
	}
}

func TestPrevAndPreviousGoBackAsWhoeverSentThem(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
	if got := b.say(stranger, "!prev"); !strings.Contains(got, "nothing to go back to") {
		t.Errorf("!prev on an idle Instance = %q, want nothing to go back to", got)
	}
	b.say(stranger, "!q blue")
	b.say(stranger, "!q ceremony")
	b.say(stranger, "!next")

	if got := b.say(stranger, "!prev"); got != "Now playing: New Order – Blue Monday." {
		t.Errorf("!prev = %q, want what plays now", got)
	}
	if want := (instance.Adder{By: "Stranger"}); p.previousBy != want {
		t.Errorf("previous by %+v, want Stranger, no User", p.previousBy)
	}
	if _, err := b.db.LinkVoiceIdentity(t.Context(), b.owner.ID, voice.TeamSpeak3.IdentityKey("", aliceTS.UID), now); err != nil {
		t.Fatal(err)
	}
	if got := b.say(aliceTS, "!previous"); got != "Now playing: New Order – Blue Monday." {
		t.Errorf("!previous = %q, want what plays now", got)
	}
	if want := (instance.Adder{AddedBy: b.owner.ID, By: "alice"}); p.previousBy != want {
		t.Errorf("previous by %+v, want alice", p.previousBy)
	}
}

func TestPrevNeedsPlaybackControl(t *testing.T) {
	b, p := newDJ(t, access.PlaySound)
	p.playing = &instance.Track{Title: "Blue Monday"}
	for _, cmd := range []string{"!prev", "!previous"} {
		if got := b.say(stranger, cmd); !strings.Contains(got, "may not") {
			t.Errorf("%s without playback control = %q, want a refusal", cmd, got)
		}
	}
	if p.previousBy != (instance.Adder{}) {
		t.Error("previous went through")
	}
	if help := b.say(stranger, "!help"); strings.Contains(help, "!prev") {
		t.Errorf("help = %q, want no !prev", help)
	}
}

func TestPauseTogglesAndResumeAndPlayAloneResume(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)

	for _, cmd := range []string{"!pause", "!resume", "!play"} {
		if got := b.say(stranger, cmd); !strings.Contains(got, "Nothing is") || p.paused {
			t.Errorf("%s with nothing playing = %q, want it to say so", cmd, got)
		}
	}

	b.say(stranger, "!play blue monday")
	if got := b.say(stranger, "!pause"); !strings.Contains(got, "Paused") || !strings.Contains(got, "Blue Monday") || !p.paused {
		t.Errorf("!pause while playing = %q, paused %v; want it paused", got, p.paused)
	}
	if got := b.say(stranger, "!pause"); !strings.Contains(got, "Resumed") || p.paused {
		t.Errorf("!pause while paused = %q, paused %v; want it resumed", got, p.paused)
	}
	if got := b.say(stranger, "!resume"); !strings.Contains(got, "Nothing is paused") {
		t.Errorf("!resume while playing = %q, want it to say nothing is paused", got)
	}
	b.say(stranger, "!pause")
	if got := b.say(stranger, "!resume"); !strings.Contains(got, "Resumed") || p.paused {
		t.Errorf("!resume while paused = %q, paused %v", got, p.paused)
	}
	b.say(stranger, "!pause")
	if got := b.say(stranger, "!p"); !strings.Contains(got, "Resumed") || p.paused || p.playing.Title != "Blue Monday" {
		t.Errorf("!p alone while paused = %q, paused %v, playing %+v; want Blue Monday resumed", got, p.paused, p.playing)
	}
	if got := b.say(stranger, "!play"); !strings.Contains(got, "Nothing is paused") || !strings.Contains(got, "#ID") {
		t.Errorf("!play alone while playing = %q, want it to say so and how to name a Track", got)
	}
	if got := b.say(stranger, "!playing"); !strings.Contains(got, "Blue Monday") {
		t.Errorf("!playing = %q", got)
	}
	b.say(stranger, "!pause")
	if got := b.say(stranger, "!playing"); !strings.Contains(got, "Paused: New Order – Blue Monday") {
		t.Errorf("!playing while paused = %q, want it to say the Track is paused", got)
	}
}

func TestPauseAndResumeNeedPlaybackControl(t *testing.T) {
	b, p := newDJ(t, access.PlaySound)
	p.playing = &instance.Track{Title: "Blue Monday"}
	for _, cmd := range []string{"!pause", "!resume", "!play"} {
		if got := b.say(stranger, cmd); !strings.Contains(got, "may not") {
			t.Errorf("%s without playback control = %q, want a refusal", cmd, got)
		}
	}
	if p.paused {
		t.Error("a Listener without playback control paused")
	}
	if help := b.say(stranger, "!help"); strings.Contains(help, "!pause") || strings.Contains(help, "!resume") {
		t.Errorf("help = %q, want neither !pause nor !resume", help)
	}

	b2, _ := newDJ(t, access.PlaybackControl)
	if help := b2.say(stranger, "!help"); !strings.Contains(help, "!pause") || !strings.Contains(help, "!resume") {
		t.Errorf("help with playback control = %q, want !pause and !resume", help)
	}
}

func TestSeekTakesAPositionOrAnOffsetAndRepliesWithTheNewPosition(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
	if got := b.say(stranger, "!seek 1:23"); !strings.Contains(got, "Nothing") {
		t.Errorf("!seek with nothing playing = %q, want it refused", got)
	}
	b.say(stranger, "!play blue monday")

	for _, c := range []struct {
		cmd  string
		want time.Duration
		says string
	}{
		{"!seek 1:23", 83 * time.Second, "1:23"},
		{"!seek +30", 113 * time.Second, "1:53"},
		{"!seek -10", 103 * time.Second, "1:43"},
		{"!seek 90", 90 * time.Second, "1:30"},
		{"!seek 1:02:03", time.Hour + 2*time.Minute + 3*time.Second, "1:02:03"},
		{"!seek 0:07", 7 * time.Second, "0:07"},
		{"!seek -1:00", 0, "0:00"},
	} {
		got := b.say(stranger, c.cmd)
		if p.position != c.want || !strings.Contains(got, c.says) || !strings.Contains(got, "Blue Monday") {
			t.Errorf("%s = %q, position %v; want %v, saying %s", c.cmd, got, p.position, c.want, c.says)
		}
	}
	for _, bad := range []string{"!seek", "!seek soon", "!seek 1:75", "!seek 1::2", "!seek +", "!seek 1:2:3:4"} {
		if got := b.say(stranger, bad); !strings.Contains(got, "!seek 1:23") || p.position != 0 {
			t.Errorf("%s = %q, position %v; want the format explained, no seek", bad, got, p.position)
		}
	}

	p.playing = &instance.Track{Title: "Radio", Live: true}
	if got := b.say(stranger, "!seek 10"); got != "Can't seek in live audio." {
		t.Errorf("!seek in live audio = %q, want it refused as live", got)
	}
}

func TestSeekWhilePausedRepliesThatItStaysPausedAtTheNewPosition(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
	b.say(stranger, "!play blue monday")
	b.say(stranger, "!pause")

	got := b.say(stranger, "!seek 1:23")
	if p.position != 83*time.Second || !p.paused {
		t.Fatalf("after !seek while paused: position %v, paused %v; want 83s, paused", p.position, p.paused)
	}
	if !strings.Contains(got, "Paused") || !strings.Contains(got, "Blue Monday") || !strings.Contains(got, "1:23") || !strings.Contains(got, "!resume") {
		t.Errorf("!seek while paused = %q, want it paused at 1:23 and how to resume", got)
	}
	if strings.Contains(got, "Playing") {
		t.Errorf("!seek while paused = %q, want it not to claim the Track plays", got)
	}
}

func TestSeekNeedsPlaybackControl(t *testing.T) {
	b, p := newDJ(t, access.PlaySound)
	p.playing = &instance.Track{Title: "Blue Monday"}
	if got := b.say(stranger, "!seek 10"); !strings.Contains(got, "may not") || p.position != 0 {
		t.Errorf("!seek without playback control = %q, position %v; want a refusal", got, p.position)
	}
	if help := b.say(stranger, "!help"); strings.Contains(help, "!seek") {
		t.Errorf("help = %q, want no !seek without playback control", help)
	}
	b2, _ := newDJ(t, access.PlaybackControl)
	if help := b2.say(stranger, "!help"); !strings.Contains(help, "!seek") {
		t.Errorf("help with playback control = %q, want !seek", help)
	}
}

func TestClearqAndCqClearTheQueueAndSayHowMuch(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
	p.playing = &instance.Track{Title: "Blue Monday"}
	p.queue = []instance.QueueItem{{Track: instance.Track{Title: "Ceremony"}}, {Track: instance.Track{Title: "Temptation"}}}

	if got := b.say(stranger, "!clearq"); got != "Cleared 2 items from the Queue." {
		t.Errorf("!clearq = %q", got)
	}
	if len(p.queue) != 0 || p.playing == nil {
		t.Errorf("after !clearq: playing %+v, queue %+v; want Blue Monday playing on and nothing queued", p.playing, p.queue)
	}
	p.queue = []instance.QueueItem{{Track: instance.Track{Title: "Ceremony"}}}
	if got := b.say(stranger, "!cq"); got != "Cleared 1 item from the Queue." {
		t.Errorf("!cq = %q", got)
	}
	if help := b.say(stranger, "!help"); !strings.Contains(help, "!clearq – clear the Queue; what plays now plays on (also !cq)") {
		t.Errorf("help = %q, want !clearq with its alias", help)
	}
}

func TestJoinMovesTheInstanceToTheCallersChannel(t *testing.T) {
	b, p := newDJ(t, access.InstanceConnect)

	if got := b.say(stranger, "!join"); got != "Coming." || p.joined != stranger.ID {
		t.Errorf("!join = %q, joined %q; want the Instance moved to the caller", got, p.joined)
	}
	p.joinErr = instance.ErrNoSuchClient
	if got := b.say(stranger, "!join"); !strings.Contains(got, "can't find you") {
		t.Errorf("!join for someone the server doesn't show = %q", got)
	}
	p.joinErr = instance.ErrNotConnected
	if got := b.say(stranger, "!join"); got != "This Instance isn't connected." {
		t.Errorf("!join while disconnected = %q", got)
	}
	p.joinErr = errors.New("wrong channel password")
	if got := b.say(stranger, "!join"); !strings.Contains(got, "couldn't join your channel") {
		t.Errorf("!join refused by the server = %q", got)
	}
}

func TestJoinNeedsConnect(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
	if got := b.say(stranger, "!join"); !strings.Contains(got, "may not") || p.joined != "" {
		t.Errorf("!join without connect = %q, joined %q; want a refusal", got, p.joined)
	}
}

func TestClearqNeedsPlaybackControl(t *testing.T) {
	b, p := newDJ(t, access.PlaySound)
	p.queue = []instance.QueueItem{{Track: instance.Track{Title: "Ceremony"}}}
	for _, cmd := range []string{"!clearq", "!cq"} {
		if got := b.say(stranger, cmd); !strings.Contains(got, "may not") {
			t.Errorf("%s without playback control = %q, want a refusal", cmd, got)
		}
	}
	if len(p.queue) != 1 {
		t.Error("the Queue was cleared")
	}
	if help := b.say(stranger, "!help"); strings.Contains(help, "!clearq") {
		t.Errorf("help = %q, want no !clearq", help)
	}
}

func TestChatSkipsAndClearsAreLogged(t *testing.T) {
	b, _ := newDJ(t, access.PlaybackControl)
	ctx := t.Context()
	if _, err := b.db.LinkVoiceIdentity(ctx, b.owner.ID, voice.TeamSpeak3.IdentityKey("", aliceTS.UID), now); err != nil {
		t.Fatal(err)
	}
	b.say(stranger, "!q blue monday")
	b.say(stranger, "!q ceremony")
	b.say(stranger, "!q ceremony")
	b.say(stranger, "!next")
	b.say(aliceTS, "!cq")
	b.say(aliceTS, "!next")

	log, err := b.db.Activity(ctx, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range slices.Backward(log) {
		got = append(got, fmt.Sprintf("%s (User %d) %s %s @%s", e.Actor, e.UserID, e.Action, e.Subject, e.Instance))
	}
	want := []string{
		"Stranger (User 0) queue.skipped New Order – Blue Monday @Lounge",
		fmt.Sprintf("alice (User %d) queue.cleared 1 item @Lounge", b.owner.ID),
		fmt.Sprintf("alice (User %d) queue.skipped New Order – Ceremony @Lounge", b.owner.ID),
	}
	if !slices.Equal(got, want) {
		t.Errorf("activity log =\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}
