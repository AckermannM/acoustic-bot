// Package instance runs Instances: it connects each one to its Voice
// server through the voice seam, keeps it connected, plays Tracks on it
// through its own audio pipeline and disconnects it cleanly.
package instance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// State is where an Instance's connection stands.
type State string

const (
	Disconnected State = "disconnected"
	Connecting   State = "connecting"
	Connected    State = "connected"
	Reconnecting State = "reconnecting"
)

// Status is an Instance's connection as of now.
type Status struct {
	State State `json:"state"`
	// Channel is the channel the Instance is in while connected.
	Channel *voice.Channel `json:"channel"`
	// Error is why the last attempt failed or the connection ended, if it
	// did on its own.
	Error string `json:"error,omitempty"`
	// NicknameProblem is why the Instance goes by another name than its
	// nickname while connected, "" if nothing is known to be wrong.
	NicknameProblem string `json:"nicknameProblem,omitempty"`
	// Playing is the Track the Instance plays, paused while it
	// reconnects.
	Playing *Track `json:"playing"`
	// Buffering is set while Playing has no audio yet, and says why; the
	// position holds still meanwhile.
	Buffering *Buffering `json:"buffering"`
	// Queue is what plays next, in order.
	Queue []QueueItem `json:"queue"`
	// Position is how far into Playing the Instance was at PositionAt,
	// in ms; 0 while nothing plays. While the Instance is connected and
	// not paused, it moves on in real time from there. PositionAt may be
	// a moment ahead, when the Track's audio starts.
	Position   int64     `json:"position"`
	PositionAt time.Time `json:"positionAt"`
	// Paused is whether playback holds still by request.
	Paused bool `json:"paused"`
	// Duration is how long Playing is, in ms; 0 when unknown or live.
	Duration int64 `json:"duration"`
	// Playlist is the Playlist the Instance plays, nil for none. It
	// resumes whenever the Queue is empty.
	Playlist *PlaylistStatus `json:"playlist"`
	// Repeat is what the Instance repeats: with one, the Track that plays
	// loops ahead of the Queue. Shuffle says how the Playlist plays; it
	// never applies to the Queue.
	Repeat  store.RepeatMode `json:"repeat"`
	Shuffle bool             `json:"shuffle"`
	// Sound is the Sound that plays over the music, nil for none.
	Sound *Sound `json:"sound"`
}

// Track is a Track, a Station or a Stream as an Instance plays it.
type Track struct {
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
	// Station is set for a Station: its ID is a Station's and its audio
	// comes live from URL. It is never downloaded.
	Station bool `json:"station"`
	// Stream is set for a Stream: audio from the link URL that isn't in
	// the Library. Its ID is 0, and Options.OpenStream opens its audio.
	Stream bool `json:"stream"`
	// Pending is set for a pending item: one item of a playlist save, the
	// Link job of this ID, that isn't saved yet. It has the title, artist
	// and duration from the playlist's listing, URL is its link, and its
	// ID is 0. Options.AwaitPending waits for its audio; once saved, it
	// becomes its Library Track (Manager.Saved).
	Pending int64 `json:"pending,omitempty"`
	// Path is the file the Track's audio is in.
	Path string `json:"-"`
	// URL is the link a Station's or a Stream's audio comes from.
	URL string `json:"-"`
	// Requester is the User who asked for a Stream: its audio comes
	// through their Egress.
	Requester int64 `json:"-"`
	// Duration is how long the Library says the Track is; 0 if unknown.
	Duration time.Duration `json:"-"`
	// Live is set for audio that plays without end, such as a Station's;
	// seeking in it is refused.
	Live bool `json:"-"`
}

// NewTrack is the Library's Track t, whose audio is in the file at path,
// as an Instance plays it.
func NewTrack(t store.Track, path string) Track {
	return Track{ID: t.ID, Title: t.Title, Artist: t.Artist, Path: path, Duration: t.Duration}
}

// NewStation is the Library's Station s as an Instance plays it: live,
// from its link.
func NewStation(s store.Station) Track {
	return Track{ID: s.ID, Title: s.Name, Station: true, URL: s.URL, Live: true}
}

// Name is how the Track is named in chat: "Artist – Title", or the title
// alone.
func (t Track) Name() string {
	if t.Artist == "" {
		return t.Title
	}
	return t.Artist + " – " + t.Title
}

// QueueItem is one entry in an Instance's Queue.
type QueueItem struct {
	// ID names the item for as long as it is queued.
	ID    int64 `json:"id"`
	Track Track `json:"track"`
	Adder
}

// Adder is who added a Queue item.
type Adder struct {
	// AddedBy is the User who added it, or 0 for someone who isn't one.
	AddedBy int64 `json:"addedBy"`
	// By names who added it, for people to read.
	By string `json:"by"`
}

// Options configures a Manager.
type Options struct {
	// Platforms are the adapters of the Voice platforms Instances can
	// connect to; each Instance uses its own platform's.
	Platforms voice.Platforms
	Log       *slog.Logger
	// Backoff is the pause before each new attempt; the zero value means
	// DefaultBackoff.
	Backoff Backoff
	// OnGiveUp, if set, is called when an Instance stops trying after a
	// failure that trying again won't fix, such as a ban.
	OnGiveUp func(id int64, err error)
	// NewEncoder starts an Instance's Opus encoder at a bitrate in bit/s; it
	// runs from the Instance's first Track until it disconnects. nil means
	// FFmpeg.
	NewEncoder func(bitrate int) (audio.Encoder, error)
	// Decode starts decoding an audio file to PCM from the position from
	// on; nil means FFmpeg.
	Decode func(path string, from time.Duration) (io.ReadCloser, error)
	// Stream starts decoding live audio from a Station's link to PCM;
	// nil means FFmpeg. Nothing of it is kept.
	Stream func(url string) (io.ReadCloser, error)
	// OpenStream starts decoding a Stream's audio to PCM from the
	// position from on; nil means the Instances play no Streams. It must
	// return at once: what takes a while, such as a download, waits for
	// the first read. Meanwhile it tells ctx's listener (package
	// progress) why the audio isn't there yet, Fetching or
	// WaitingForEgress, and the Instance shows the Stream as buffering.
	OpenStream func(ctx context.Context, t Track, from time.Duration) (io.ReadCloser, error)
	// Upcoming, if set, is told each Stream or pending item that comes
	// up next in an Instance's Queue, as it is queued, the Queue is
	// reordered or what was before it leaves, so that its audio can be
	// fetched or saved ahead. It must return at once.
	Upcoming func(t Track)
	// AwaitPending waits until the pending item t (Track.Pending) is
	// saved, and returns the Library Track it became; nil means the
	// Instances play no pending items. Meanwhile it tells ctx's listener
	// (package progress) why the audio isn't there yet, Fetching for the
	// download or WaitingForEgress, and the Instance shows the item as
	// buffering. It is called when the item comes up to play, which is
	// when it matters most that it is saved soon.
	AwaitPending func(ctx context.Context, t Track) (Track, error)
	// Chat, if set, answers the chat messages an Instance receives, one
	// at a time; the Instance sends back what it returns, unless "".
	Chat func(ctx context.Context, id int64, m voice.Message) string
	// Store, if set, counts each play of a Track and has the Instances'
	// now-playing settings.
	Store Store
	// Fallback, if set, returns what an Instance plays when it has nothing
	// to play: its startup source when it connects (startup), its idle
	// source when the Queue and Playlist run out. The zero Source is
	// nothing.
	Fallback func(ctx context.Context, id int64, startup bool) (Source, error)
}

// Store is what Instances need from the database.
type Store interface {
	Instance(ctx context.Context, id int64) (store.Instance, error)
	CountPlay(ctx context.Context, trackID int64) error
	SetInstanceChannel(ctx context.Context, id int64, channelID, password string) error
}

// Backoff is how long an Instance waits before attempt n+1 after n
// consecutive failures: Initial, multiplied by Factor after each failure,
// never more than Max, randomised by up to Jitter (a fraction) either way.
//
// A pause matters twice over on TeamSpeak: the server bans an IP that opens
// several connections in quick succession, and it answers 521 ("too many
// clones") for about a minute while a ghost session of the same identity
// lingers.
type Backoff struct {
	Initial time.Duration
	Max     time.Duration
	Factor  float64
	Jitter  float64
}

// DefaultBackoff starts at 2 s and doubles up to a minute, with 20 %
// jitter so that Instances dropped together don't retry in lockstep.
var DefaultBackoff = Backoff{Initial: 2 * time.Second, Max: time.Minute, Factor: 2, Jitter: 0.2}

// Delay returns the pause after n consecutive failures, n >= 1.
func (b Backoff) Delay(n int) time.Duration {
	d := float64(b.Initial)
	for i := 1; i < n && d < float64(b.Max); i++ {
		d *= b.Factor
	}
	d = min(d, float64(b.Max))
	if b.Jitter > 0 {
		d *= 1 + b.Jitter*(2*rand.Float64()-1)
	}
	return time.Duration(d)
}

// AttemptTimeout bounds one attempt to connect, so that a server that
// never answers shows up as a failure and is tried again.
const AttemptTimeout = 30 * time.Second

// voiceHost is the host of a Voice server, whichever port it is on.
type voiceHost struct {
	platform voice.PlatformID
	host     string
}

// Manager runs the Host's Instances, by Instance ID.
type Manager struct {
	o    Options
	log  *slog.Logger
	mu   sync.Mutex
	runs map[int64]*run
	// ended holds the last Status of Instances that stopped on their own.
	ended map[int64]Status
	// closed is set by Shutdown; nothing connects after it.
	closed bool
	// nextAttempt is, per Voice server host on a platform that spaces them
	// out, when the next attempt may start.
	nextAttempt map[voiceHost]time.Time
	// volumes are the Instances' volumes in percent, running or not, and
	// repeats and shuffles how they play Playlists.
	volumes  map[int64]int
	repeats  map[int64]store.RepeatMode
	shuffles map[int64]bool
	// behaviours are how the Instances behave in their channels.
	behaviours map[int64]Behaviour
	// lastItem is the ID of the last Queue item added, on any Instance.
	lastItem int64

	// wmu guards watchers. It is taken after any other lock, never
	// before.
	wmu      sync.Mutex
	watchers map[*Watcher]bool
}

// ErrNotConnected is returned for an Instance that isn't connected right
// now.
var ErrNotConnected = errors.New("the Instance isn't connected")

var (
	// ErrNoSuchItem is returned for a Queue item that isn't queued.
	ErrNoSuchItem = errors.New("no such item in the Queue")
	// ErrNothingBefore is returned by Previous when nothing plays and the
	// play history is empty.
	ErrNothingBefore = errors.New("nothing to go back to")
	// ErrNothingPlaying is returned for pausing or seeking an Instance
	// that plays nothing.
	ErrNothingPlaying = errors.New("nothing is playing")
	// ErrNotPaused is returned for resuming an Instance that isn't paused.
	ErrNotPaused = errors.New("nothing is paused")
	// ErrNotSeekable is returned for a seek in live audio, such as a
	// Station's.
	ErrNotSeekable = errors.New("can't seek in live audio")
	// errNoStreams fails a Stream on Instances that can't open one.
	errNoStreams = errors.New("this Host plays no Streams")
	// errNoPending fails a pending item on Instances that can't wait for
	// one.
	errNoPending = errors.New("this Host saves no playlists")
)

// NewManager returns a Manager with no Instance running.
func NewManager(o Options) *Manager {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	if o.Backoff == (Backoff{}) {
		o.Backoff = DefaultBackoff
	}
	if o.NewEncoder == nil {
		o.NewEncoder = func(bitrate int) (audio.Encoder, error) {
			return audio.NewFFmpegEncoder(audio.FFmpegOptions{Bitrate: bitrate, Log: log})
		}
	}
	if o.Decode == nil {
		o.Decode = audio.Decode
	}
	if o.Stream == nil {
		o.Stream = audio.Stream
	}
	return &Manager{
		o: o, log: log, runs: map[int64]*run{}, ended: map[int64]Status{},
		nextAttempt: map[voiceHost]time.Time{}, volumes: map[int64]int{},
		repeats: map[int64]store.RepeatMode{}, shuffles: map[int64]bool{}, behaviours: map[int64]Behaviour{},
		watchers: map[*Watcher]bool{},
	}
}

// Config is what the Instance connects with.
func Config(in store.Instance) voice.Config {
	return voice.Config{
		Platform:        in.Identity.Platform,
		Identity:        in.Identity.Secret,
		Address:         in.Settings.ServerAddress,
		Community:       in.Identity.Community,
		ServerPassword:  in.Settings.ServerPassword,
		Nickname:        in.Settings.Nickname,
		Channel:         in.Settings.Channel,
		ChannelID:       in.Settings.ChannelID,
		ChannelPassword: in.Settings.ChannelPassword,
	}
}

// Supports reports whether Instances can connect to that Voice platform.
func (m *Manager) Supports(platform voice.PlatformID) bool {
	_, ok := m.o.Platforms[platform]
	return ok
}

// NewIdentity generates a fresh identity for a new Instance on that Voice
// platform. It returns voice.ErrNoNewIdentity where that can't be done.
func (m *Manager) NewIdentity(ctx context.Context, platform voice.PlatformID) (voice.Identity, error) {
	p, err := m.platform(platform)
	if err != nil {
		return voice.Identity{}, err
	}
	generator, ok := p.(voice.IdentityGenerator)
	if !ok {
		return voice.Identity{}, voice.ErrNoNewIdentity
	}
	return generator.NewIdentity(ctx)
}

// CheckAccount signs in to the installation at address with a bot account's
// token and returns what the account can reach. It doesn't keep the token.
func (m *Manager) CheckAccount(ctx context.Context, platform voice.PlatformID, address, token string) (voice.Account, error) {
	p, err := m.platform(platform)
	if err != nil {
		return voice.Account{}, err
	}
	checker, ok := p.(voice.AccountChecker)
	if !ok {
		return voice.Account{}, fmt.Errorf("no bot accounts on Voice platform %q", platform)
	}
	return checker.CheckAccount(ctx, address, token)
}

// platform returns the adapter of that Voice platform. Without one, trying
// again won't help, so the error is a voice.ErrRefused.
func (m *Manager) platform(id voice.PlatformID) (voice.Platform, error) {
	p, ok := m.o.Platforms[id]
	if !ok {
		return nil, fmt.Errorf("%w: this Host can't connect to the Voice platform %q", voice.ErrRefused, id)
	}
	return p, nil
}

// Connect starts connecting the Instance with cfg and keeps it connected
// until Disconnect. It does nothing while the Instance is already running.
func (m *Manager) Connect(id int64, cfg voice.Config) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.runs[id]; ok || m.closed {
		return
	}
	delete(m.ended, id)
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{m: m, id: id, cfg: cfg, cancel: cancel, done: make(chan struct{}),
		announcing: make(chan struct{}, 1), status: Status{State: Connecting}}
	m.runs[id] = r
	go r.loop(ctx)
	defer m.Changed(id)
}

// Disconnect stops the Instance and waits until it has left its Voice
// server, or until ctx ends. Disconnecting an Instance that isn't running
// does nothing.
func (m *Manager) Disconnect(ctx context.Context, id int64) error {
	m.mu.Lock()
	r, ok := m.runs[id]
	delete(m.ended, id)
	m.mu.Unlock()
	if !ok {
		return nil
	}
	r.cancel()
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Reconfigure gives a running Instance new settings for its next attempt,
// including one after a drop. Of a live connection, it changes only the
// nickname, on a platform where that works (voice.Renamer).
// Reconfiguring an Instance that isn't running does nothing.
func (m *Manager) Reconfigure(id int64, cfg voice.Config) {
	m.mu.Lock()
	r, ok := m.runs[id]
	m.mu.Unlock()
	if !ok {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	renamed := r.cfg.Nickname != cfg.Nickname
	r.cfg = cfg
	if s, ok := r.session.(voice.Renamer); ok && renamed {
		s.SetNickname(cfg.Nickname)
	}
}

// HideNowPlaying takes what plays out of the Instance's description, after the
// setting that shows it there was switched off.
func (m *Manager) HideNowPlaying(id int64) {
	m.mu.Lock()
	r := m.runs[id]
	m.mu.Unlock()
	if r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.announceLocked(nil, "", "")
	}
}

// Move moves the connected Instance to the channel with that ID. Should
// the connection drop, the Instance comes back to that channel.
func (m *Manager) Move(ctx context.Context, id int64, channelID, password string) error {
	r, s := m.session(id)
	if s == nil {
		return ErrNotConnected
	}
	// Remember last channel may save the channel before Move returns.
	r.mu.Lock()
	r.asked = askedMove{channelID: channelID, password: password}
	r.mu.Unlock()
	if err := s.Move(ctx, channelID, password); err != nil {
		return err
	}
	r.mu.Lock()
	r.cfg.Channel, r.cfg.ChannelID, r.cfg.ChannelPassword = s.Channel().Path, channelID, password
	r.mu.Unlock()
	return nil
}

// Reply answers the chat message m that the connected Instance received,
// where m was sent, after its command has already returned: for answers
// that take a while.
func (m *Manager) Reply(ctx context.Context, id int64, msg voice.Message, text string) error {
	_, s := m.session(id)
	if s == nil {
		return ErrNotConnected
	}
	return s.Reply(ctx, msg, text)
}

// Channels returns the channels on the connected Instance's Voice server.
func (m *Manager) Channels(id int64) ([]voice.Channel, error) {
	_, s := m.session(id)
	if s == nil {
		return nil, ErrNotConnected
	}
	return s.Channels(), nil
}

// Play plays t on the Instance in place of what plays now. While the
// Instance reconnects, it starts once the Instance is back.
func (m *Manager) Play(id int64, t Track) error {
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	return r.play(t)
}

// Stop stops what the Instance plays. The Queue stays.
func (m *Manager) Stop(id int64) error {
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.playlist = nil
	r.stopLocked()
	return nil
}

// Next ends what the Instance plays and plays the first Queue item, else
// the Playlist's next Track, else its idle source.
func (m *Manager) Next(id int64) error {
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return ErrNotConnected
	}
	ok := r.nextLocked()
	r.mu.Unlock()
	if !ok {
		r.fallback(false)
	}
	return nil
}

// previousRestart is how far into a Track Previous starts it again
// rather than going back to the Track before.
const previousRestart = 3 * time.Second

// historyMax is how many Tracks an Instance's play history keeps.
const historyMax = 20

// Previous goes back on the Instance. Within the first 3 s of a Track, or
// while nothing plays, it plays the latest Track of the play history and
// puts the current Track back at Queue position 1: as the Queue item it
// was, or else as one added by, who pressed previous.
// Later in a Track, or with no history, it starts the current Track again.
// With neither a Track nor history it returns ErrNothingBefore.
//
// After stop, nothing plays, so the latest Track of the history is the
// one stop ended, or the last to end on its own: Previous plays that one
// again, from its start, rather than the one before it, on purpose.
func (m *Manager) Previous(id int64, by Adder) error {
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	m.mu.Lock()
	m.lastItem++
	itemID := m.lastItem
	m.mu.Unlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return ErrNotConnected
	}
	var cur *playing
	if r.player != nil {
		if p, ok := r.player.Playing().(playing); ok {
			cur = &p
		}
	}
	hist := r.history
	if cur != nil && cur.recorded {
		// The current Track is the latest in the history.
		hist = hist[:len(hist)-1]
	}
	// With nothing playing (after stop, or once the Queue ran out), the
	// latest Track of the history is the one that played last: it plays
	// again below, and nothing returns to the Queue.
	// A Track gone from the Library neither starts again nor returns to
	// the Queue.
	if cur != nil && cur.gone {
		cur = nil
	}
	if cur != nil && (len(hist) == 0 || cur.from+r.player.Position() > previousRestart) {
		return r.playLocked(*cur, true)
	}
	if len(hist) == 0 {
		return ErrNothingBefore
	}
	// The Track it goes back to keeps the Queue item it came with, so
	// that it returns to the Queue as that item if it is left in turn.
	back := hist[len(hist)-1]
	if err := r.playLocked(back, true); err != nil {
		return err
	}
	r.history = hist[:len(hist)-1]
	if cur != nil {
		it := QueueItem{ID: itemID, Track: cur.Track, Adder: by}
		if cur.item != nil {
			it = *cur.item
		}
		r.queue = slices.Insert(r.queue, 0, it)
		r.upcomingLocked()
	}
	return nil
}

// Pause holds what the Instance plays where it is, without a timeout and
// through reconnects, until Resume, or until next, play now or stop plays
// something else. Pausing a paused Instance does nothing.
func (m *Manager) Pause(id int64) error {
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return ErrNotConnected
	}
	if r.player == nil || r.player.Playing() == nil {
		return ErrNothingPlaying
	}
	// A pause by request stays when someone joins.
	r.aloneHeld = false
	if r.player.Paused() {
		return nil
	}
	if !r.player.Pause() {
		return ErrNothingPlaying
	}
	r.describeLocked()
	return nil
}

// Resume plays what the Instance paused on from where it stopped.
func (m *Manager) Resume(id int64) error {
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return ErrNotConnected
	}
	if r.player == nil || !r.player.Resume() {
		return ErrNotPaused
	}
	r.describeLocked()
	return nil
}

// SeekTo plays the Track that plays on the Instance from the position pos
// on. The Instance's decoder restarts there; its encoder keeps running.
// A position below 0 is 0; one at or past the Track's end acts like Next.
func (m *Manager) SeekTo(id int64, pos time.Duration) error {
	return m.seek(id, func(time.Duration) time.Duration { return pos })
}

// SeekBy is SeekTo d on from the position that plays now, or back from it
// for a negative d.
func (m *Manager) SeekBy(id int64, d time.Duration) error {
	return m.seek(id, func(now time.Duration) time.Duration { return now + d })
}

// seek seeks the Track that plays to target, given the position that
// plays now.
func (m *Manager) seek(id int64, target func(now time.Duration) time.Duration) error {
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return ErrNotConnected
	}
	var p playing
	ok := false
	if r.player != nil {
		p, ok = r.player.Playing().(playing)
	}
	switch {
	case !ok:
		r.mu.Unlock()
		return ErrNothingPlaying
	case p.Live:
		r.mu.Unlock()
		return ErrNotSeekable
	}
	pos := max(target(p.from+max(r.player.Position(), 0)), 0)
	if p.Duration > 0 && pos >= p.Duration {
		started := r.nextLocked()
		r.mu.Unlock()
		if !started {
			r.fallback(false)
		}
		return nil
	}
	defer r.mu.Unlock()
	src, p, err := r.decodeLocked(p, pos)
	if err != nil {
		return err
	}
	// Past the end of a Track whose length is unknown, the audio ends
	// before any of it is heard: ended then moves on like next.
	h := heard{ReadCloser: src, heard: new(atomic.Bool)}
	p.heard = h.heard
	// A seek keeps a pause: the audio then waits, paused, for Resume.
	r.player.Seek(h, p)
	m.Changed(id)
	return nil
}

// PlayPlaylist plays p on the Instance from its start, in place of what
// plays now; the Queue stays and wins whenever a Track ends.
func (m *Manager) PlayPlaylist(id int64, p Playlist) error {
	return m.playPlaylist(id, p, func(shuffle bool) *activePlaylist {
		return newActivePlaylist(p, shuffle)
	})
}

// PlayPlaylistAt plays p on the Instance like PlayPlaylist, but starting
// at its Track at index at (from 0): in order, the Tracks before it are
// skipped; shuffled, every other Track follows it in a random order.
// Repeat starts the Playlist over as a whole.
func (m *Manager) PlayPlaylistAt(id int64, p Playlist, at int) error {
	if len(p.Tracks) > 0 && (at < 0 || at >= len(p.Tracks)) {
		return errNoSuchIndex
	}
	return m.playPlaylist(id, p, func(shuffle bool) *activePlaylist {
		return newActivePlaylistAt(p, at, shuffle)
	})
}

// playPlaylist plays p on the Instance in place of what plays now, in the
// order start makes from the Instance's shuffle.
func (m *Manager) playPlaylist(id int64, p Playlist, start func(shuffle bool) *activePlaylist) error {
	if len(p.Tracks) == 0 {
		return ErrEmptyPlaylist
	}
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return ErrNotConnected
	}
	return r.playPlaylistLocked(start(m.shuffle(id)))
}

// playPlaylistLocked plays a in place of what plays now, or keeps the
// Playlist that played before when none of a's Tracks start. r.mu is
// held.
func (r *run) playPlaylistLocked(a *activePlaylist) error {
	old := r.playlist
	r.playlist = a
	if !r.playlistLocked() {
		r.playlist = old
		return errNothingStarts
	}
	return nil
}

// SetRepeat sets what the Instance repeats, from the next time a Track
// ends.
func (m *Manager) SetRepeat(id int64, mode store.RepeatMode) {
	m.mu.Lock()
	m.repeats[id] = mode
	m.mu.Unlock()
	m.Changed(id)
}

// SetShuffle sets whether the Instance shuffles its Playlist. A Playlist
// that plays changes the order of what is left of it.
func (m *Manager) SetShuffle(id int64, on bool) {
	m.mu.Lock()
	m.shuffles[id] = on
	r := m.runs[id]
	m.mu.Unlock()
	if r != nil {
		r.mu.Lock()
		if r.playlist != nil {
			r.playlist.reorder(on)
		}
		r.mu.Unlock()
	}
	m.Changed(id)
}

// Restore gives the Instance the playback settings it keeps across
// restarts, volume, repeat and shuffle, and its Behaviour.
func (m *Manager) Restore(in store.Instance) {
	m.SetVolume(in.ID, in.Volume)
	m.SetRepeat(in.ID, in.Repeat)
	m.SetShuffle(in.ID, in.Shuffle)
	m.SetBehaviour(in.ID, BehaviourOf(in.Settings))
}

// repeat is what the Instance repeats.
func (m *Manager) repeat(id int64) store.RepeatMode {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.repeats[id]; ok {
		return v
	}
	return store.RepeatOff
}

// shuffle is whether the Instance shuffles Playlists.
func (m *Manager) shuffle(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.shuffles[id]
}

// Enqueue adds it to the Instance's Queue, at its end or, with front, at
// position 1, and returns its position. While nothing plays it plays at
// once instead, at position 0. The item's ID is assigned here.
func (m *Manager) Enqueue(id int64, it QueueItem, front bool) (int, error) {
	return m.EnqueueAll(id, []QueueItem{it}, front)
}

// EnqueueAll adds items to the Instance's Queue in their order, at its end
// or, with front, from position 1, and returns the first one's position.
// While nothing plays the first plays at once instead, at position 0. The
// items' IDs are assigned here.
func (m *Manager) EnqueueAll(id int64, items []QueueItem, front bool) (int, error) {
	r := m.running(id)
	if r == nil {
		return 0, ErrNotConnected
	}
	items = slices.Clone(items)
	m.mu.Lock()
	for i := range items {
		m.lastItem++
		items[i].ID = m.lastItem
	}
	m.mu.Unlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return 0, ErrNotConnected
	}
	if len(items) == 0 {
		return len(r.queue), nil
	}
	pos := 1
	if r.player == nil || r.player.Playing() == nil {
		if err := r.startItemLocked(items[0]); err != nil {
			return 0, err
		}
		items, pos = items[1:], 0
		front = true
	}
	defer m.Changed(id)
	defer r.upcomingLocked()
	if front {
		r.queue = slices.Insert(r.queue, 0, items...)
		return pos, nil
	}
	r.queue = append(r.queue, items...)
	return len(r.queue) - len(items) + 1, nil
}

// RemoveFromQueue removes the Queue item with that ID.
func (m *Manager) RemoveFromQueue(id, itemID int64) error {
	return m.editQueue(id, itemID, func(q []QueueItem, i int) []QueueItem {
		return slices.Delete(q, i, i+1)
	})
}

// MoveInQueue moves the Queue item with that ID to position, counted from
// 1 and kept within the Queue.
func (m *Manager) MoveInQueue(id, itemID int64, position int) error {
	return m.editQueue(id, itemID, func(q []QueueItem, i int) []QueueItem {
		to := min(max(position, 1), len(q)) - 1
		it := q[i]
		q = slices.Delete(q, i, i+1)
		return slices.Insert(q, to, it)
	})
}

// ClearQueue removes every Queue item and returns how many it removed.
// What plays now plays on, and the Playlist and idle source carry on after
// it as before.
func (m *Manager) ClearQueue(id int64) (int, error) {
	r := m.running(id)
	if r == nil {
		return 0, ErrNotConnected
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	n := len(r.queue)
	if n > 0 {
		r.queue = nil
		m.Changed(id)
	}
	return n, nil
}

// editQueue applies edit to the Instance's Queue and the index of the
// item with that ID.
func (m *Manager) editQueue(id, itemID int64, edit func([]QueueItem, int) []QueueItem) error {
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.queue, func(it QueueItem) bool { return it.ID == itemID })
	if i < 0 {
		return ErrNoSuchItem
	}
	r.queue = edit(slices.Clone(r.queue), i)
	r.upcomingLocked()
	m.Changed(id)
	return nil
}

// ForgetTrack removes the Track with that ID, which left the Library, from
// every Instance's Queue and play history. Where it plays, it plays on to
// its end, since its audio is already open, but nothing starts it again:
// not previous, not repeat one.
func (m *Manager) ForgetTrack(trackID int64) {
	m.forgetAll(func(t Track) bool { return t.isTrack() && t.ID == trackID })
}

// ForgetStation removes the Station with that ID, which left the Library,
// from every Instance's Queue and play history, as ForgetTrack does for a
// Track. Where it plays, it plays on until it ends.
func (m *Manager) ForgetStation(stationID int64) {
	m.forgetAll(func(t Track) bool { return t.Station && t.ID == stationID })
}

// ForgetStreams removes every Stream from every Instance's Queue and play
// history, as streaming links was switched off, so yt-dlp doesn't run for
// them later. A Stream that plays plays on to its end, as ForgetTrack
// lets a Track, and nothing starts it again.
func (m *Manager) ForgetStreams() {
	m.forgetAll(func(t Track) bool { return t.Stream })
}

// isTrack reports whether t is a Track from the Library, not a Station or
// a Stream.
func (t Track) isTrack() bool { return !t.Station && !t.Stream && t.Pending == 0 }

func (m *Manager) forgetAll(gone func(Track) bool) {
	for _, r := range m.allRuns() {
		if r.forget(gone) {
			m.Changed(r.id)
		}
	}
}

// forget removes what is gone from the Queue and play history, as
// ForgetTrack does, and reports whether either changed.
func (r *run) forget(gone func(Track) bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := len(r.queue) + len(r.history)
	r.queue = slices.DeleteFunc(slices.Clone(r.queue), func(it QueueItem) bool { return gone(it.Track) })
	r.history = slices.DeleteFunc(slices.Clone(r.history), func(p playing) bool { return gone(p.Track) })
	r.upcomingLocked()
	if r.player != nil {
		r.player.Retag(func(tag any) any {
			p, ok := tag.(playing)
			if !ok || !gone(p.Track) {
				return tag
			}
			// It is no longer in the play history.
			p.gone, p.recorded = true, false
			return p
		})
	}
	return n != len(r.queue)+len(r.history)
}

// RenameTrack gives the Track with that ID, whose metadata was edited, its
// new title and artist wherever an Instance has it queued, playing or in
// its play history, and announces the change. A Playlist that plays keeps
// its Tracks as they were when it started.
func (m *Manager) RenameTrack(trackID int64, title, artist string) {
	m.rename(func(t *Track) bool {
		if !t.isTrack() || t.ID != trackID {
			return false
		}
		t.Title, t.Artist = title, artist
		return true
	})
}

// RenameStation gives the Station s, whose name or link was edited, its
// new name and link wherever an Instance has it queued or in its play
// history, and its new name where it plays; that plays on from the link
// it opened.
func (m *Manager) RenameStation(s Track) {
	m.rename(func(t *Track) bool {
		if !t.Station || t.ID != s.ID {
			return false
		}
		t.Title, t.URL = s.Title, s.URL
		return true
	})
}

func (m *Manager) rename(rename func(*Track) bool) {
	for _, r := range m.allRuns() {
		if r.rename(rename) {
			m.Changed(r.id)
		}
	}
}

// rename applies rename to every Track the Instance has queued, playing or
// in its play history, as RenameTrack does, and reports whether an
// Instance event must announce it: one where the Track plays is announced
// by the new description.
func (r *run) rename(rename func(*Track) bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	changed := false
	q := slices.Clone(r.queue)
	for i := range q {
		changed = rename(&q[i].Track) || changed
	}
	r.queue = q
	h := slices.Clone(r.history)
	for i := range h {
		var ok bool
		h[i], ok = h[i].renamed(rename)
		changed = ok || changed
	}
	r.history = h
	plays := false
	if r.player != nil {
		r.player.Retag(func(tag any) any {
			p, ok := tag.(playing)
			if !ok {
				return tag
			}
			p, plays = p.renamed(rename)
			return p
		})
	}
	if plays {
		// The description names it.
		r.describeLocked()
	}
	return changed && !plays
}

// allRuns returns the running Instances.
func (m *Manager) allRuns() []*run {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*run, 0, len(m.runs))
	for _, r := range m.runs {
		out = append(out, r)
	}
	return out
}

// SetVolume sets the Instance's volume in percent, 0 to 100, at once if it
// plays and for whenever it plays next.
func (m *Manager) SetVolume(id int64, percent int) {
	percent = min(max(percent, 0), 100)
	m.mu.Lock()
	m.volumes[id] = percent
	r := m.runs[id]
	m.mu.Unlock()
	if r != nil {
		r.mu.Lock()
		r.applyGainLocked()
		r.mu.Unlock()
	}
	m.Changed(id)
}

func (m *Manager) volume(id int64) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.volumes[id]; ok {
		return v
	}
	return store.DefaultVolume
}

// gain is the Player's gain for a volume in percent. Loudness is heard on
// a log scale, so the volume is in decibels: 100 % is full scale, each
// percent less is 0.5 dB quieter (50 % is −25 dB), and 0 % is silent.
func gain(percent int) float64 {
	if percent <= 0 {
		return 0
	}
	return math.Pow(10, float64(percent-100)*dBPerPercent/20)
}

// dBPerPercent is how much quieter each percent below 100 % is.
const dBPerPercent = 0.5

func (m *Manager) running(id int64) *run {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runs[id]
}

// awaitTurn waits until an attempt to connect to address on platform may
// start, and books that turn. It returns ctx's error if ctx ends first; then
// no turn is booked.
func (m *Manager) awaitTurn(ctx context.Context, platform voice.PlatformID, address string) error {
	spacing := platform.Properties().ConnectSpacing
	if spacing == 0 {
		return ctx.Err()
	}
	key := voiceHost{platform, hostOf(address)}
	for {
		m.mu.Lock()
		now := time.Now()
		wait := m.nextAttempt[key].Sub(now)
		if wait <= 0 {
			m.nextAttempt[key] = now.Add(spacing)
			m.mu.Unlock()
			return nil
		}
		m.mu.Unlock()
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// hostOf returns the host of a Voice server address, port or not, in lower
// case: the server bans by IP, so every port of a host shares its turns.
func hostOf(address string) string {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = strings.Trim(address, "[]")
	}
	return strings.ToLower(host)
}

// forget removes r from the running Instances, keeping its last Status
// if one is given. A newer run of the same Instance is left alone.
func (m *Manager) forget(r *run, last *Status) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.runs[r.id] != r {
		return
	}
	delete(m.runs, r.id)
	if last != nil {
		m.ended[r.id] = *last
	}
	defer m.Changed(r.id)
}

// session returns the Instance's run and its live Session, if any.
func (m *Manager) session(id int64) (*run, voice.Session) {
	m.mu.Lock()
	r, ok := m.runs[id]
	m.mu.Unlock()
	if !ok {
		return nil, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r, r.session
}

// Status returns the Instance's connection status.
func (m *Manager) Status(id int64) Status {
	m.mu.Lock()
	r, ok := m.runs[id]
	ended, stopped := m.ended[id]
	m.mu.Unlock()
	var st Status
	switch {
	case stopped:
		st = ended
		st.Queue, st.Playlist, st.Sound = []QueueItem{}, nil, nil
	case !ok:
		st = Status{State: Disconnected, Queue: []QueueItem{}}
	default:
		st = r.getStatus()
	}
	st.Repeat, st.Shuffle = m.repeat(id), m.shuffle(id)
	return st
}

// Shutdown disconnects every Instance cleanly and waits until they have
// left their Voice servers, or until ctx ends.
func (m *Manager) Shutdown(ctx context.Context) {
	m.mu.Lock()
	m.closed = true
	runs := make([]*run, 0, len(m.runs))
	for _, r := range m.runs {
		runs = append(runs, r)
	}
	m.mu.Unlock()
	for _, r := range runs {
		r.cancel()
	}
	for _, r := range runs {
		select {
		case <-r.done:
		case <-ctx.Done():
			return
		}
	}
}

// run is one running Instance: a loop that connects it and stays with it.
type run struct {
	m      *Manager
	id     int64
	cancel context.CancelFunc
	done   chan struct{}

	mu sync.Mutex
	// cfg is what the next attempt connects with; Move changes its
	// channel.
	cfg     voice.Config
	status  Status
	session voice.Session
	// player is the audio pipeline, from the first Track on.
	player *audio.Player
	// queue is what plays next. It lasts while the run does, through
	// reconnects.
	queue []QueueItem
	// playlist is the Playlist that plays whenever the Queue is empty, if
	// any.
	playlist *activePlaylist
	// history is the play history: the Tracks that started, the latest
	// last, each with the Queue item it came from, if any, but for those
	// started by Previous and loops. It lasts while the run does.
	history []playing
	// started is set once the run has connected and played its startup
	// source.
	started bool
	// plays counts the starts and stops of what plays, so that a Track's
	// end is acted on only while nothing has happened since.
	plays uint64
	// announced counts the changes of what plays, and described the
	// changes of the description, so that only the latest of each is
	// announced.
	announced, described uint64
	// showing is set while the Voice server may show a description the run
	// has set.
	showing bool
	// announcing has a value while something is announced, which keeps
	// announcements in order.
	announcing chan struct{}
	// stopped is set once the run ends; nothing plays after it.
	stopped bool
	// ducked is set while others talk in the Instance's channel, muted
	// while Alone mode mutes it, and alone while nobody else is there.
	ducked, muted, alone bool
	// aloneHeld is set while Alone mode holds the Track that plays.
	aloneHeld bool
	// followTried is the channel Follow me last tried to move to, until
	// the client it follows is somewhere else.
	followTried string
	// here is the channel the Session was last seen in, "" until it is.
	here string
	// shown is that channel as last announced to the Watchers, and
	// misnamed the Status.NicknameProblem.
	shown    voice.Channel
	misnamed string
	// present are the UIDs of the clients last seen in that channel,
	// sorted. Watchers hear when they change: that changes who may play
	// a Sound there.
	present []string
	// asked is the last move the Instance was asked for, with the
	// channel's password.
	asked askedMove
	// upcoming is the Queue item last told to Options.Upcoming.
	upcoming int64
}

// upcomingLocked tells Options.Upcoming about the first Queue item, if it
// is a Stream or pending item not told about yet. r.mu is held.
func (r *run) upcomingLocked() {
	f := r.m.o.Upcoming
	if f == nil || len(r.queue) == 0 || r.queue[0].ID == r.upcoming {
		return
	}
	it := r.queue[0]
	r.upcoming = it.ID
	if it.Track.Stream || it.Track.Pending != 0 {
		f(it.Track)
	}
}

// play plays t in place of what plays now.
func (r *run) play(t Track) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return ErrNotConnected
	}
	return r.startLocked(t)
}

// playing is what an Instance's Player plays: the Track, which start it
// is, and where in the Track its audio starts.
type playing struct {
	Track
	play uint64
	// item is the Queue item it came from, if any.
	item *QueueItem
	// recorded is whether it is the latest Track in the play history.
	recorded bool
	// gone is set once the Track left the Library while it played: it
	// plays on to its end, but nothing starts it again.
	gone bool
	// from is where in the Track its decoder started.
	from time.Duration
	// heard is set, for audio a seek started, once some of it was read;
	// it is nil for audio that didn't start with a seek.
	heard *atomic.Bool
	// buffer follows whether the audio is there yet, for audio that may
	// not be (a Stream's); nil for other audio.
	buffer *buffer
}

// renamed returns p with rename applied to its Track and to the Queue item
// it came from, and whether rename changed either.
func (p playing) renamed(rename func(*Track) bool) (playing, bool) {
	ok := rename(&p.Track)
	if p.item != nil {
		it := *p.item
		if rename(&it.Track) {
			p.item, ok = &it, true
		}
	}
	return p, ok
}

// seekWentPastTheEnd reports whether p started with a seek and ended
// without any audio: the seek went past the end of a Track whose length
// is unknown.
func (p playing) seekWentPastTheEnd() bool {
	return p.heard != nil && !p.heard.Load()
}

// heard is a source that marks heard once some of it is read.
type heard struct {
	io.ReadCloser
	heard *atomic.Bool
}

func (h heard) Read(b []byte) (int, error) {
	n, err := h.ReadCloser.Read(b)
	if n > 0 {
		h.heard.Store(true)
	}
	return n, err
}

// ended plays what comes next after the Track tagged tag ended on its own,
// unless something else started or someone stopped it since: the same
// Track again with repeat one, else the next one. An end that a seek past
// the end caused isn't one on its own: like next, it plays the next one.
func (r *run) ended(tag any) {
	r.mu.Lock()
	p, ok := tag.(playing)
	if !ok || r.stopped || r.player == nil || p.play != r.plays {
		r.mu.Unlock()
		return
	}
	if r.m.repeat(r.id) == store.RepeatOne && !p.seekWentPastTheEnd() && !p.gone {
		err := r.loopLocked(p)
		if err == nil {
			r.mu.Unlock()
			return
		}
		r.m.log.Warn("a looping Track didn't start again", "instance", r.id, "track", p.ID, "err", err)
	}
	started := r.nextLocked()
	r.mu.Unlock()
	if !started {
		r.fallback(false)
	}
}

// nextLocked plays the first Queue item that starts, else the Playlist's
// next Track that starts, and reports whether one did. Otherwise it stops
// playing. r.mu is held.
func (r *run) nextLocked() bool {
	for len(r.queue) > 0 {
		it := r.queue[0]
		r.queue = r.queue[1:]
		err := r.startItemLocked(it)
		if err == nil {
			r.upcomingLocked()
			return true
		}
		r.m.log.Warn("a queued Track didn't start", "instance", r.id, "track", it.Track.ID, "err", err)
	}
	if r.playlistLocked() {
		return true
	}
	r.stopLocked()
	return false
}

// stopLocked stops what plays, if anything. r.mu is held.
func (r *run) stopLocked() {
	r.plays++
	if r.player != nil {
		r.player.Stop()
		r.nowPlayingLocked(nil)
	}
}

// playlistLocked plays the Playlist's next Track that starts and reports
// whether one did; when none does, the Playlist ends. r.mu is held.
func (r *run) playlistLocked() bool {
	if r.playlist == nil {
		return false
	}
	repeat := r.m.repeat(r.id) == store.RepeatPlaylist
	shuffle := r.m.shuffle(r.id)
	// Every Track failing once is enough: repeat would go round forever.
	for range len(r.playlist.p.Tracks) {
		t, ok := r.playlist.next(repeat, shuffle)
		if !ok {
			break
		}
		err := r.startLocked(t)
		if err == nil {
			return true
		}
		r.m.log.Warn("a Playlist's Track didn't start", "instance", r.id, "track", t.ID, "err", err)
	}
	r.playlist = nil
	r.m.Changed(r.id)
	return false
}

// fallbackTimeout bounds looking up an Instance's idle or startup source.
const fallbackTimeout = 10 * time.Second

// fallback plays the Instance's startup source, or its idle source, if it
// has one and still has nothing to play by the time it is looked up.
func (r *run) fallback(startup bool) {
	f := r.m.o.Fallback
	if f == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), fallbackTimeout)
	defer cancel()
	src, err := f(ctx, r.id, startup)
	if err != nil {
		r.m.log.Error("look up what to play when idle", "instance", r.id, "startup", startup, "err", err)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	busy := r.player != nil && r.player.Playing() != nil
	if r.stopped || busy || len(r.queue) > 0 || r.playlist != nil {
		return
	}
	switch {
	case src.Playlist != nil:
		r.playlist = newActivePlaylist(*src.Playlist, r.m.shuffle(r.id))
		r.playlistLocked()
	case src.Track != nil:
		if err := r.startLocked(*src.Track); err != nil {
			r.m.log.Warn("the idle or startup Track didn't start", "instance", r.id, "track", src.Track.ID, "err", err)
		}
	}
}

// startLocked starts the audio pipeline if need be, plays t on it and
// adds it to the play history. r.mu is held.
func (r *run) startLocked(t Track) error {
	return r.recordLocked(playing{Track: t})
}

// startItemLocked is startLocked for the Queue item it. r.mu is held.
func (r *run) startItemLocked(it QueueItem) error {
	return r.recordLocked(playing{Track: it.Track, item: &it})
}

// recordLocked plays p and adds it, with the Queue item it came from, to
// the play history, which keeps the latest historyMax Tracks. r.mu is
// held.
func (r *run) recordLocked(p playing) error {
	rec := p
	rec.recorded = true
	if err := r.playLocked(rec, true); err != nil {
		return err
	}
	r.history = append(r.history, p)
	if n := len(r.history) - historyMax; n > 0 {
		r.history = slices.Delete(r.history, 0, n)
	}
	return nil
}

// loopLocked plays p again after it ended, with repeat one: the loop
// counts as a play but isn't announced. r.mu is held.
func (r *run) loopLocked(p playing) error {
	return r.playLocked(p, false)
}

// playLocked starts the audio pipeline if need be and plays p on it,
// announcing it if announce. r.mu is held.
func (r *run) playLocked(p playing, announce bool) error {
	src, p, err := r.decodeLocked(p, 0)
	if err != nil {
		return err
	}
	r.player.Play(src, p)
	if !announce {
		r.countLocked(p.Track)
		return nil
	}
	r.nowPlayingLocked(&p.Track)
	return nil
}

// decodeLocked starts the audio pipeline if need be and starts decoding p
// from the position from on. It returns the audio, and p as a new start
// to tag it with on the Player. r.mu is held.
func (r *run) decodeLocked(p playing, from time.Duration) (io.ReadCloser, playing, error) {
	if err := r.startPlayerLocked(); err != nil {
		return nil, p, err
	}
	var src io.ReadCloser
	var err error
	var buf *buffer
	switch {
	case p.Station:
		src, err = r.m.o.Stream(p.URL)
	case p.Pending != 0 && r.m.o.AwaitPending == nil:
		err = errNoPending
	case p.Pending != 0:
		buf = r.newBuffer(BufferDownloading)
		src = buf.source(r.pendingSource(progress.With(context.Background(), buf.tell), p.Track, from))
	case p.Stream && r.m.o.OpenStream == nil:
		err = errNoStreams
	case p.Stream:
		buf = r.newBuffer(BufferFetching)
		src, err = r.m.o.OpenStream(progress.With(context.Background(), buf.tell), p.Track, from)
		if err == nil {
			src = buf.source(src)
		}
	default:
		src, err = r.m.o.Decode(p.Path, from)
	}
	if err != nil {
		return nil, p, fmt.Errorf("decode the Track: %w", err)
	}
	r.plays++
	p.play, p.from, p.heard, p.buffer = r.plays, from, nil, buf
	return src, p, nil
}

// startPlayerLocked starts the audio pipeline, with its one encoder, if it
// isn't running yet. r.mu is held.
func (r *run) startPlayerLocked() error {
	if r.player != nil {
		return nil
	}
	enc, err := r.m.o.NewEncoder(bitrateOf(r.session))
	if err != nil {
		return fmt.Errorf("start the audio encoder: %w", err)
	}
	r.player = audio.NewPlayer(audio.PlayerOptions{
		Encoder:      enc,
		Volume:       r.gainLocked(),
		MaxFrameSize: r.cfg.Platform.Properties().MaxOpusFrame,
		Log:          r.m.log.With("instance", r.id),
		OnEnd:        r.ended,
		OnSoundEnd:   r.soundEnded,
	})
	if r.session != nil {
		r.player.Attach(r.session)
	}
	return nil
}

// nicknameProblem says why s goes by another name than its nickname, "" if
// nothing is known to be wrong.
func nicknameProblem(s voice.Session) string {
	if r, ok := s.(voice.Renamer); ok {
		return r.NicknameProblem()
	}
	return ""
}

// bitrateOf is the bitrate for music in the Session's channel: the channel's
// own, up to what the encoder makes use of. Without a Session it is the
// highest, until there is one.
func bitrateOf(s voice.Session) int {
	if s != nil {
		if b := s.Channel().Bitrate; b > 0 {
			return min(b, audio.MaxBitrate)
		}
	}
	return audio.MaxBitrate
}

// nowPlayingTimeout bounds counting a play and announcing it.
const nowPlayingTimeout = 10 * time.Second

// nowPlayingLocked counts a play of t, or of nothing for nil, and says so
// on the Voice server as the Instance's settings ask, in the background.
// When Tracks change quickly, only the last is announced; every one is
// counted. r.mu is held.
func (r *run) nowPlayingLocked(t *Track) {
	chat, desc := "", ""
	if t != nil {
		chat, desc = "Now playing: "+t.Name(), "♪ "+t.Name()
	}
	r.announced++
	r.announceLocked(t, chat, desc)
}

// describeLocked names the Track that plays in the description, marked
// paused or playing, as the Instance's settings ask. r.mu is held.
func (r *run) describeLocked() {
	p, ok := r.player.Playing().(playing)
	if !ok {
		r.m.Changed(r.id)
		return
	}
	desc := "♪ " + p.Name()
	if b := p.buffer.status(); b != nil {
		desc = b.text(p.Track)
	}
	if r.player.Paused() {
		desc = "⏸ " + p.Name()
	}
	r.announceLocked(nil, "", desc)
}

// announceLocked counts a play of count, if not nil, sends chat to the
// channel and sets the description to desc, as the Instance's settings
// ask, in the background; a description set before the setting was switched
// off is cleared. The chat message goes out only while no newer
// Track was announced, and the description is set only while no newer one
// was. r.mu is held.
func (r *run) announceLocked(count *Track, chat, desc string) {
	r.m.Changed(r.id)
	st := r.m.o.Store
	if st == nil {
		return
	}
	r.described++
	chatSeq, descSeq := r.announced, r.described
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), nowPlayingTimeout)
		defer cancel()
		log := r.m.log.With("instance", r.id)
		if count != nil {
			countPlay(ctx, st, log, *count)
		}
		in, err := st.Instance(ctx, r.id)
		if err != nil {
			log.Error("look up now-playing settings", "err", err)
			return
		}
		r.announcing <- struct{}{}
		defer func() { <-r.announcing }()
		// The announcement before may have taken long, such as to wait out
		// a rate limit: this one has its own time.
		ctx, cancel = context.WithTimeout(context.Background(), nowPlayingTimeout)
		defer cancel()
		r.mu.Lock()
		s := r.session
		latestChat, latestDesc := chatSeq == r.announced, descSeq == r.described
		r.mu.Unlock()
		if s == nil {
			return
		}
		if in.Settings.NowPlayingInChat && chat != "" && latestChat {
			if err := s.SendChannelMessage(ctx, chat); err != nil {
				log.Warn("couldn't announce a Track in chat", "err", err)
			}
		}
		if latestDesc {
			if err := r.showDescription(ctx, s, desc, in.Settings.NowPlayingInDescription); err != nil {
				log.Warn("couldn't set the description", "err", err)
			}
		}
	}()
}

// showDescription sets the description to desc if the setting for it is on,
// and otherwise clears what the run has set before. One caller at a time.
func (r *run) showDescription(ctx context.Context, s voice.Session, desc string, on bool) error {
	r.mu.Lock()
	showing := r.showing
	r.showing = showing || on && desc != ""
	r.mu.Unlock()
	switch {
	case !on && !showing:
		return nil
	case !on:
		desc = ""
	}
	if err := s.SetDescription(ctx, desc); err != nil {
		return err
	}
	r.mu.Lock()
	r.showing = desc != ""
	r.mu.Unlock()
	return nil
}

// countLocked counts a play of t without announcing it, in the
// background. r.mu is held.
func (r *run) countLocked(t Track) {
	r.m.Changed(r.id)
	st := r.m.o.Store
	if st == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), nowPlayingTimeout)
		defer cancel()
		countPlay(ctx, st, r.m.log.With("instance", r.id), t)
	}()
}

// countPlay counts a play of t; a Track no longer in the Library isn't
// counted, and neither is a Station or a Stream, which have no play count.
func countPlay(ctx context.Context, st Store, log *slog.Logger, t Track) {
	if !t.isTrack() {
		return
	}
	if err := st.CountPlay(ctx, t.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Error("count a play", "track", t.ID, "err", err)
	}
}

// stopPlayer ends the audio pipeline for good.
func (r *run) stopPlayer() {
	r.mu.Lock()
	p := r.player
	r.player, r.stopped = nil, true
	r.mu.Unlock()
	if p != nil {
		p.Close()
	}
}

func (r *run) getStatus() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.status
	if r.session != nil {
		ch := r.session.Channel()
		st.Channel = &ch
		st.NicknameProblem = nicknameProblem(r.session)
	}
	st.PositionAt = time.Now()
	if r.player != nil {
		if p, ok := r.player.Playing().(playing); ok {
			t := p.Track
			st.Playing = &t
			pos := r.player.Position()
			if pos < 0 {
				// The Track starts reaching the Voice server shortly.
				st.PositionAt, pos = st.PositionAt.Add(-pos), 0
			}
			st.Position = (p.from + pos).Milliseconds()
			st.Duration = t.Duration.Milliseconds()
			st.Paused = r.player.Paused()
			st.Buffering = p.buffer.status()
		}
		if s, ok := r.player.Sound().(Sound); ok {
			st.Sound = &s
		}
	}
	st.Queue = slices.Clone(r.queue)
	if st.Queue == nil {
		st.Queue = []QueueItem{}
	}
	if r.playlist != nil {
		st.Playlist = r.playlist.status()
	}
	return st
}

// errAttemptTimedOut is an attempt that took longer than AttemptTimeout.
var errAttemptTimedOut = errors.New("the Voice server didn't answer in time")

// kickRetries is how many attempts an Instance makes to return after a
// server kick before it gives up.
const kickRetries = 10

// errSessionEnded stands in for a Session that ended without a cause.
var errSessionEnded = errors.New("the connection ended")

// loop connects the Instance and reconnects it after each failure that
// is worth another attempt, until the run is cancelled.
func (r *run) loop(ctx context.Context) {
	defer func() {
		r.stopPlayer()
		r.m.forget(r, nil)
		close(r.done)
	}()
	log := r.m.log.With("instance", r.id)
	failures := 0
	// returning is set from a server kick the Instance returns after until
	// it is back, and retries counts its attempts meanwhile.
	returning, retries := false, 0
	for {
		connected, err := r.connectOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if connected {
			// It was connected until now, so this is a fresh failure.
			failures, returning = 0, false
		}
		failures++
		if err == nil {
			err = errSessionEnded
		}
		switch {
		case connected && errors.Is(err, voice.ErrKicked) && r.m.behaviour(r.id).ReturnAfterKick:
			returning, retries = true, 0
		case voice.Permanent(err):
			r.giveUp(err)
			return
		case returning:
			retries++
			if retries >= kickRetries {
				r.giveUp(fmt.Errorf("didn't return after a server kick in %d attempts: %w", kickRetries, err))
				return
			}
		}
		delay := r.m.o.Backoff.Delay(failures)
		log.Warn("Instance lost its connection; trying again", "err", err, "attempt", failures, "delay", delay)
		r.setStatus(nil, Status{State: Reconnecting, Error: err.Error()})
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return
		}
	}
}

// connectOnce makes one attempt and, if it connects, stays with the Session
// until it ends. It reports whether it connected, and why the attempt
// failed or the Session ended: nil only for a Session that ended without a
// cause, or when ctx ended.
func (r *run) connectOnce(ctx context.Context) (bool, error) {
	r.mu.Lock()
	cfg := r.cfg
	r.mu.Unlock()
	platform, err := r.m.platform(cfg.Platform)
	if err != nil {
		return false, err
	}
	if err := r.m.awaitTurn(ctx, cfg.Platform, cfg.Address); err != nil {
		return false, err
	}
	attemptCtx, cancel := context.WithTimeoutCause(ctx, AttemptTimeout, errAttemptTimedOut)
	s, err := platform.Connect(attemptCtx, cfg)
	cancel()
	if err != nil {
		if errors.Is(context.Cause(attemptCtx), errAttemptTimedOut) {
			err = errAttemptTimedOut
		}
		return false, err
	}
	r.setStatus(s, Status{State: Connected})
	go r.chat(ctx, s)
	r.mu.Lock()
	if renamer, ok := s.(voice.Renamer); ok && r.cfg.Nickname != cfg.Nickname {
		// It was edited during the attempt.
		renamer.SetNickname(r.cfg.Nickname)
	}
	if r.player != nil && r.player.Playing() != nil {
		// What the last Session showed may have ended with it.
		r.describeLocked()
	}
	first := !r.started
	r.started = true
	r.mu.Unlock()
	if first {
		r.fallback(true)
	}
	// The startup source plays first, so that Alone mode holds it too.
	go r.watch(ctx, s)
	select {
	case <-s.Done():
		return true, s.Err()
	case <-ctx.Done():
		_ = s.Disconnect(context.Background())
		r.setStatus(nil, Status{State: Disconnected})
		return true, nil
	}
}

// chatReplyTimeout bounds handling and answering one chat message.
const chatReplyTimeout = 10 * time.Second

// chat answers the Session's chat messages until it ends.
func (r *run) chat(ctx context.Context, s voice.Session) {
	for m := range s.Messages() {
		if r.m.o.Chat == nil {
			continue
		}
		mctx, cancel := context.WithTimeout(ctx, chatReplyTimeout)
		if reply := r.m.o.Chat(mctx, r.id, m); reply != "" {
			if err := s.Reply(mctx, m, reply); err != nil {
				r.m.log.Warn("Instance couldn't answer in chat", "instance", r.id, "err", err)
			}
		}
		cancel()
	}
}

// giveUp stops the run for good after err.
func (r *run) giveUp(err error) {
	r.m.log.Error("Instance stopped trying to connect", "instance", r.id, "err", err)
	st := Status{State: Disconnected, Error: err.Error()}
	r.setStatus(nil, st)
	r.m.forget(r, &st)
	if r.m.o.OnGiveUp != nil {
		r.m.o.OnGiveUp(r.id, err)
	}
}

// setStatus records the run's Session, nil while it has none, and status.
// The audio follows the Session: without one, playback holds still.
func (r *run) setStatus(s voice.Session, st Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.session, r.status = s, st
	// A new Session finds out afresh where it is and whether it is alone.
	r.alone, r.here, r.followTried = false, "", ""
	r.m.Changed(r.id)
	if r.player == nil {
		return
	}
	if s != nil {
		r.player.SetBitrate(bitrateOf(s))
		r.player.Attach(s)
	} else {
		r.player.Detach()
	}
}
