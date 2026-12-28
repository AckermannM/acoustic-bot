package instance

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// Behaviour is how an Instance behaves in its channel (PRD 4.2).
type Behaviour struct {
	// TalkDuck is the volume music plays at while others talk in the
	// Instance's channel, in percent of its volume.
	TalkDuck int
	// SoundDuck is the volume music plays at while a Sound plays, in
	// percent of its volume.
	SoundDuck int
	// Alone is what it does while alone in its channel, or there only with
	// bots.
	Alone store.AloneMode
	// Follow is the UID of the client whose channel the Instance moves to
	// whenever they move; "" follows nobody. It is looked for only on the
	// Instance's own Voice server, so it is one on that Voice platform and
	// installation.
	Follow string
	// RememberChannel makes the channel the Instance is moved to, by
	// anyone, its channel from then on, if it can join it by itself.
	RememberChannel bool
	// ReturnAfterKick makes the Instance reconnect after a server kick,
	// with backoff, up to 10 times.
	ReturnAfterKick bool
}

// BehaviourOf is the Behaviour an Instance's settings ask for.
func BehaviourOf(set store.InstanceSettings) Behaviour {
	return Behaviour{
		TalkDuck:        set.TalkDuckVolume,
		SoundDuck:       set.SoundDuckVolume,
		Alone:           set.AloneMode,
		Follow:          set.FollowUID,
		RememberChannel: set.RememberChannel,
		ReturnAfterKick: set.ReturnAfterKick,
	}
}

// SetBehaviour sets how the Instance behaves in its channel, from now on.
func (m *Manager) SetBehaviour(id int64, b Behaviour) {
	m.mu.Lock()
	m.behaviours[id] = b
	r := m.runs[id]
	m.mu.Unlock()
	if r != nil {
		// A new duck volume applies to what ducks now.
		r.mu.Lock()
		r.applyGainLocked()
		r.mu.Unlock()
		if s := r.currentSession(); s != nil {
			r.react(s)
		}
	}
}

// ErrNoSuchClient is returned by Join for a client who isn't on the
// Instance's Voice server.
var ErrNoSuchClient = errors.New("no such client on the Voice server")

// Join moves the connected Instance to the channel of the client with that
// ID, as Move does.
func (m *Manager) Join(ctx context.Context, id int64, clientID string) error {
	_, s := m.session(id)
	if s == nil {
		return ErrNotConnected
	}
	clients := s.Clients()
	i := slices.IndexFunc(clients, func(c voice.Client) bool { return c.ID == clientID })
	if i < 0 {
		return ErrNoSuchClient
	}
	to := clients[i].ChannelID
	if to == s.Channel().ID {
		return nil
	}
	return m.Move(ctx, id, to, "")
}

// Where returns the IDs of the connected Instances whose channel holds a
// client with one of those Voice identities, lowest first: "where I am".
func (m *Manager) Where(who []voice.IdentityKey) []int64 {
	var ids []int64
	for _, r := range m.allRuns() {
		r.mu.Lock()
		s, platform, address := r.session, r.cfg.Platform, r.cfg.Address
		r.mu.Unlock()
		if s == nil {
			continue
		}
		here := s.Channel().ID
		if slices.ContainsFunc(s.Clients(), func(c voice.Client) bool {
			k := platform.IdentityKey(address, c.UID)
			return c.ChannelID == here && k.Valid() && slices.Contains(who, k)
		}) {
			ids = append(ids, r.id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (m *Manager) behaviour(id int64) Behaviour {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.behaviours[id]; ok {
		return b
	}
	return Behaviour{TalkDuck: 100, SoundDuck: 100}
}

// watch reacts to what happens in the Session's channel until it ends.
func (r *run) watch(_ context.Context, s voice.Session) {
	r.react(s)
	for range s.Changes() {
		r.react(s)
	}
}

// currentSession returns the run's live Session, or nil.
func (r *run) currentSession() voice.Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.session
}

// react brings the Instance in line with its channel as s sees it now.
func (r *run) react(s voice.Session) {
	b := r.m.behaviour(r.id)
	ch := s.Channel()
	here := ch.ID
	alone, talking, follow := true, false, ""
	var present []string
	for _, c := range s.Clients() {
		if c.ChannelID == here {
			present = append(present, c.UID)
			// Two Instances in one channel would otherwise keep each other
			// playing and turn each other down.
			if !c.Bot {
				alone, talking = false, talking || c.Talking
			}
		}
		if b.Follow != "" && c.UID == b.Follow && follow == "" {
			follow = c.ChannelID
		}
	}

	slices.Sort(present)
	todo := r.reactLocked(s, b, ch, talking, alone, follow, slices.Compact(present))
	if todo.announce {
		r.m.Changed(r.id)
	}
	ctx, cancel := context.WithTimeout(context.Background(), reactTimeout)
	defer cancel()
	if todo.remember != nil {
		r.remember(ctx, *todo.remember)
	}
	if todo.follow != "" {
		if err := s.Move(ctx, todo.follow, ""); err != nil {
			r.m.log.Warn("Instance couldn't follow its client", "instance", r.id, "channel", todo.follow, "err", err)
		}
	}
}

// askedMove is a move the Instance was asked for.
type askedMove struct {
	channelID, password string
}

// reactTimeout bounds what the Instance does by itself in reaction to its
// channel: a move, or saving its channel.
const reactTimeout = 10 * time.Second

// reaction is what react does after reactLocked, without holding r.mu.
type reaction struct {
	// follow is the channel Follow me moves the Instance to, if any.
	follow string
	// remember is the channel to save as the Instance's own, if any.
	remember *voice.Config
	// announce is set when the Watchers must know: the Voice identities in
	// the Instance's channel changed, which changes who may play a Sound
	// there, or the channel itself did, such as whether the Instance is heard
	// in it, or why it goes by another name than its nickname.
	announce bool
}

// reactLocked is react under r.mu: it ducks, mutes or holds the Track, has it
// encoded at the channel's bitrate, and returns what is left to do. follow is
// the channel of the client the Instance follows, if any; present are the
// UIDs in its channel, sorted.
func (r *run) reactLocked(s voice.Session, b Behaviour, ch voice.Channel, talking, alone bool, follow string, present []string) reaction {
	r.mu.Lock()
	defer r.mu.Unlock()
	var todo reaction
	if r.session != s {
		return todo
	}
	here := ch.ID
	misnamed := nicknameProblem(s)
	if !slices.Equal(r.present, present) || r.shown != ch || r.misnamed != misnamed {
		r.present, r.shown, r.misnamed, todo.announce = present, ch, misnamed, true
	}
	muted := alone && b.Alone == store.AloneMute
	if r.ducked != talking || r.muted != muted {
		r.ducked, r.muted = talking, muted
		r.applyGainLocked()
	}
	r.aloneLocked(alone, b.Alone == store.AloneStop)
	if r.player != nil {
		r.player.SetBitrate(bitrateOf(s))
	}

	moved := r.here != "" && r.here != here
	r.here = here
	// It couldn't come back by itself to a channel it can't join.
	if moved && b.RememberChannel && ch.Unavailable == "" {
		// A move the Instance was asked for keeps its password; nobody
		// told it one for a channel it was dragged into.
		password := ""
		if r.asked.channelID == here {
			password = r.asked.password
		}
		r.cfg.Channel, r.cfg.ChannelID, r.cfg.ChannelPassword = "", here, password
		cfg := r.cfg
		todo.remember = &cfg
	}

	switch {
	case follow == "" || follow == here:
		r.followTried = ""
	case follow != r.followTried:
		r.followTried = follow
		todo.follow = follow
	}
	return todo
}

// remember saves the channel in cfg as the Instance's own.
func (r *run) remember(ctx context.Context, cfg voice.Config) {
	st := r.m.o.Store
	if st == nil {
		return
	}
	if err := st.SetInstanceChannel(ctx, r.id, cfg.ChannelID, cfg.ChannelPassword); err != nil {
		r.m.log.Error("remember the Instance's channel", "instance", r.id, "err", err)
		return
	}
	r.m.Changed(r.id)
}

// aloneLocked holds the Track that plays when the Instance becomes alone
// in its channel, if hold, and plays it on when someone joins. A Track a
// User paused, or something started meanwhile, is left as it is. r.mu is
// held.
func (r *run) aloneLocked(alone, hold bool) {
	became := alone && !r.alone
	r.alone = alone
	if r.player == nil {
		return
	}
	if r.aloneHeld && !r.player.Paused() {
		// Something else plays now.
		r.aloneHeld = false
	}
	switch {
	case became && hold && !r.aloneHeld && r.player.Playing() != nil && !r.player.Paused():
		r.aloneHeld = r.player.Pause()
		r.describeLocked()
	case !alone && r.aloneHeld:
		r.aloneHeld = false
		r.player.Resume()
		r.describeLocked()
	}
}

// gainLocked is the Player's gain for the music at the Instance's volume,
// ducked while others talk and while a Sound plays, both if both, and
// silent while muted. r.mu is held.
func (r *run) gainLocked() float64 {
	if r.muted {
		return 0
	}
	v := r.m.volume(r.id)
	b := r.m.behaviour(r.id)
	if r.ducked {
		v = v * b.TalkDuck / 100
	}
	if r.player != nil && r.player.Sound() != nil {
		v = v * b.SoundDuck / 100
	}
	return gain(v)
}

// applyGainLocked gives the Player the gains the Instance plays the music
// and the Sound at now, without restarting its encoder. r.mu is held.
func (r *run) applyGainLocked() {
	if r.player == nil {
		return
	}
	r.player.SetVolume(r.gainLocked())
	if s, ok := r.player.Sound().(Sound); ok {
		r.player.SetSoundVolume(r.soundGainLocked(s))
	}
}
