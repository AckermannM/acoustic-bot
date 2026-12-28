package fluxer

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/invaliduser231/fluxer-go"
	fluxervoice "github.com/invaliduser231/fluxer-go/voice"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

const (
	// joinTimeout bounds joining a voice channel or moving to one: the
	// gateway's answer and the room.
	joinTimeout = 15 * time.Second
	// leaveTimeout bounds waiting for the gateway to confirm that the bot
	// left voice.
	leaveTimeout = 3 * time.Second
	// leaveRetry is the pause before telling a gateway that was just
	// reconnecting once more that the bot leaves.
	leaveRetry = 100 * time.Millisecond
	// settleTime is how long the gateway and the room get to say why the bot
	// is out of voice: in the spike their reports came in either order,
	// within a few milliseconds or not at all.
	settleTime = 900 * time.Millisecond
	// calmTime is how long a room must have worked since it last reconnected
	// to count as healthy.
	calmTime = 5 * time.Second
)

var (
	errTooSlow = errors.New("the Voice server didn't let the bot into the voice channel in time")
	// errLeaving cancels a join or move when the Session ends.
	errLeaving = errors.New("the Session is ending")
	// errSuperseded fails joining a room that the gateway has replaced with
	// another meanwhile.
	errSuperseded = errors.New("the bot account was moved again meanwhile")
)

// place is where the bot account is in voice. fluxer-go's voice module joins
// the rooms, but doesn't get to see the bot's own voice state: a move of the
// bot's own reports it out of voice for a moment, and the module would take
// that for the end and forget the connection, which then stays in the
// channel as a ghost.
type place struct {
	community string
	gateway   *fluxer.Session
	manager   *fluxervoice.Manager
	// module is the voice module's own router, with only the events it may
	// see.
	module   *fluxer.Router
	joinRoom JoinRoom
	// barred says why the bot can't join the channel with that ID, "" if it
	// can.
	barred func(channelID string) string
	// moved is called when the bot is in another channel, others talk there,
	// or a moderator muted it or no longer does; lost when it is out of voice without
	// having left. Neither may block.
	moved func()
	lost  func(error)

	// op is held while joining, moving or leaving, and guards conn.
	op   sync.Mutex
	conn *fluxervoice.Conn

	mu sync.Mutex
	// channelID is the channel the bot is in, and connID its connection to
	// voice, "" while it has none.
	channelID, connID string
	// barredThere is whether the bot couldn't have joined that channel by
	// itself, as when a moderator dragged it there.
	barredThere bool
	// silenced says why nobody hears the bot, as far as the gateway says so
	// about its connection.
	silenced string
	// token is that of the gateway's latest grant, and room the room joined
	// last.
	token string
	room  *joinedRoom
	// offline is set while the gateway connection is down.
	offline bool
	// change is the join or move under way, or nil.
	change *change
	// passing is set from a move of the bot's own until the gateway has
	// reported it out of the old channel, or in the new one.
	passing bool
	// leaving is set for good once the bot leaves voice, and left closed
	// once it is out.
	leaving bool
	left    chan struct{}
}

// change is a join or move under way.
type change struct {
	cancel context.CancelCauseFunc
	// granted is set once the gateway allowed it: the bot is no longer
	// where it was.
	granted bool
	// arrived gets a value once the gateway has reported the bot in a
	// channel since.
	arrived chan struct{}
}

// joinedRoom is a Room the bot joined. place.mu guards its fields.
type joinedRoom struct {
	Room
	token string
	// repairing is set while it reconnects, and trouble is when that last
	// began or ended.
	repairing bool
	trouble   time.Time
	// ended is why it is over, "" while it isn't.
	ended string
}

// calm reports whether nothing has been wrong with the room for a while, as
// far as it said so. place.mu is held.
func (r *joinedRoom) calm() bool {
	return r.ended == "" && !r.repairing && time.Since(r.trouble) > calmTime
}

func newPlace(community string, gateway *fluxer.Session, join JoinRoom, barred func(string) string, events *fluxer.Router, moved func(), lost func(error)) *place {
	p := &place{community: community, gateway: gateway, module: fluxer.NewRouter(),
		joinRoom: join, barred: barred, moved: moved, lost: lost, left: make(chan struct{})}
	p.manager = fluxervoice.NewManager(gateway, p.module)
	p.manager.Connect = p.connectRoom
	gateway.Observe = func(step string) {
		if step == "disconnect" {
			p.setOffline(true)
		}
	}
	fluxer.On(events, func(*fluxer.Resumed) { p.setOffline(false) })
	fluxer.On(events, func(*fluxer.Ready) { p.onReady() })
	fluxer.On(events, p.onGrant)
	fluxer.On(events, p.onRefusal)
	fluxer.On(events, func(e *fluxer.VoiceStateUpdate) { p.onState(e.VoiceState) })
	return p
}

// currentRoom returns the room the bot is in, or nil: outside voice, and from
// the moment the gateway lets it into another room until it has joined it.
func (p *place) currentRoom() Room {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.room == nil || p.leaving || p.connID == "" || p.room.token != p.token {
		return nil
	}
	return p.room
}

// pass hands an event that place has seen to the voice module.
func (p *place) pass(event string, data json.RawMessage) {
	switch event {
	case "VOICE_SERVER_UPDATE", "GATEWAY_ERROR":
		p.module.Handle(event, data)
	}
}

// onGrant sees the gateway allow a join or move, or someone else move the
// bot; the voice module then joins the room.
func (p *place) onGrant(e *fluxer.VoiceServerUpdate) {
	if e.GuildID != p.community {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.connID, p.token = e.ConnectionID, e.Token
	if p.change != nil {
		p.change.granted = true
	}
}

// onRefusal sees the gateway refuse a join or move. The voice module lets a
// refused move wait forever.
func (p *place) onRefusal(e *fluxer.GatewayError) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.change != nil && strings.HasPrefix(e.Code, "VOICE_") {
		p.change.cancel(classifyVoice(e))
	}
}

// onState sees where the gateway has the bot's own connection.
func (p *place) onState(s fluxer.VoiceState) {
	barred := p.barred(s.ChannelID)
	p.mu.Lock()
	if p.connID == "" || s.ConnectionID != p.connID {
		p.mu.Unlock()
		return
	}
	if s.ChannelID != "" {
		silenced := silencedBy(s)
		moved := p.channelID != s.ChannelID
		if moved {
			p.barredThere = barred != ""
		}
		changed := moved || p.silenced != silenced
		p.channelID, p.silenced = s.ChannelID, silenced
		// Before the gateway has allowed a move, this is still about where
		// the bot is moving from, such as another channel it was dragged to.
		if p.change == nil || p.change.granted {
			p.passing = false
		}
		if p.change != nil && p.change.granted {
			select {
			case p.change.arrived <- struct{}{}:
			default:
			}
		}
		p.mu.Unlock()
		if changed {
			p.moved()
		}
		return
	}
	if p.passing {
		p.passing = false
		p.mu.Unlock()
		return
	}
	p.connID = ""
	leaving := p.leaving
	if leaving {
		close(p.left)
	}
	p.mu.Unlock()
	if !leaving {
		time.AfterFunc(settleTime, p.judge)
	}
}

// silencedBy says why nobody hears the bot in that voice state, or "".
func silencedBy(s fluxer.VoiceState) string {
	if s.Mute || s.Deaf {
		return "a moderator muted the bot account"
	}
	return ""
}

// judge decides why the gateway reported the bot out of voice, once that has
// settled. The gateway says the same after a moderator's disconnect and after
// a lost connection, but in the former case the room was healthy until then
// (ADR 0006).
func (p *place) judge() {
	p.mu.Lock()
	room, channelID, barredBefore, offline := p.room, p.channelID, p.barredThere, p.offline
	removed := room != nil && room.ended == reasonRemoved
	calm := room != nil && room.calm()
	p.mu.Unlock()
	barred := p.barred(channelID)
	switch {
	case barred != "" && !barredBefore:
		p.lost(fmt.Errorf("the bot account had to leave the voice channel: %s", barred))
	case !offline && (removed || calm && room.Connected()):
		p.lost(errKicked)
	default:
		p.lost(errLeftVoice)
	}
}

// onReady sees a new gateway session begin. A voice connection belongs to the
// session it was made in, so Fluxer ends one from before.
func (p *place) onReady() {
	p.mu.Lock()
	p.offline = false
	orphaned := p.connID != "" && !p.leaving
	p.mu.Unlock()
	if orphaned {
		p.lost(errNewGatewaySession)
	}
}

func (p *place) setOffline(offline bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.offline = offline
}

// inAttempt marks the context of a join or move of the bot's own.
type inAttempt struct{}

// connectRoom joins a room for fluxer-go's voice module: for a join or move
// of the bot's own, or because someone else moved the bot or the channel's
// region changed. The module keeps a failure of the latter kind to itself.
func (p *place) connectRoom(ctx context.Context, endpoint, token string, _ *lksdk.RoomCallback, _ bool) (fluxervoice.Room, error) {
	ctx, stop := context.WithTimeoutCause(ctx, joinTimeout, errTooSlow)
	defer stop()
	room, err := p.enterRoom(ctx, endpoint, token)
	if err == nil {
		return moduleRoom{room}, nil
	}
	if ctx.Value(inAttempt{}) == nil {
		p.mu.Lock()
		// Without a connection to voice, judge decides.
		matters := !p.leaving && p.connID != "" && p.token == token
		p.mu.Unlock()
		if matters {
			p.lost(fmt.Errorf("couldn't follow to the voice channel's new room: %w", err))
		}
	}
	return nil, err
}

// enterRoom joins the room at endpoint and makes it the bot's.
func (p *place) enterRoom(ctx context.Context, endpoint, token string) (*joinedRoom, error) {
	if endpoint == "" {
		return nil, errors.New("the Voice server gave no address for the voice channel")
	}
	r := &joinedRoom{token: token}
	room, err := p.joinRoom(ctx, endpoint, token, RoomEvents{
		Lost:           func(reason string) { p.roomEnded(r, reason) },
		Reconnecting:   func() { p.setRepairing(r, true) },
		Reconnected:    func() { p.setRepairing(r, false) },
		TalkingChanged: p.moved,
	})
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	r.Room = room
	current := !p.leaving && p.token == token
	if current {
		p.room = r
	}
	ended := r.ended != ""
	p.mu.Unlock()
	if !current {
		room.Disconnect()
		return nil, errSuperseded
	}
	if ended {
		time.AfterFunc(settleTime, func() { p.checkEnded(r) })
	}
	return r, nil
}

// setRepairing notes that r began to reconnect, or that it worked.
func (p *place) setRepairing(r *joinedRoom, repairing bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r.repairing, r.trouble = repairing, time.Now()
}

// roomEnded sees a room end that the bot didn't leave.
func (p *place) roomEnded(r *joinedRoom, reason string) {
	p.mu.Lock()
	r.ended = cmp.Or(reason, "no reason given")
	current := p.room == r
	p.mu.Unlock()
	if current {
		time.AfterFunc(settleTime, func() { p.checkEnded(r) })
	}
}

// checkEnded ends the Session because r ended, unless that turned out to be
// part of something else: a move, a new region, or the bot being out of voice
// altogether, which is judge's to explain.
func (p *place) checkEnded(r *joinedRoom) {
	p.mu.Lock()
	matters := !p.leaving && p.room == r && p.token == r.token && p.connID != ""
	reason := r.ended
	p.mu.Unlock()
	if matters {
		p.lost(fmt.Errorf("lost the voice connection: %s", reason))
	}
}

// channel returns the ID of the channel the bot is in, or "".
func (p *place) channel() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.channelID
}

// talking returns the ID of the channel the bot is in and the connections to
// voice of who talks there, as far as its room can tell now.
func (p *place) talking() (channelID string, connIDs []string) {
	if room := p.currentRoom(); room != nil && room.Connected() {
		connIDs = room.Talking()
	}
	return p.channel(), connIDs
}

// silence says why nobody hears the bot, as far as the gateway says so about
// its connection, or "".
func (p *place) silence() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.silenced
}

// join joins the voice channel with that ID, from outside voice.
func (p *place) join(ctx context.Context, channelID string) error {
	p.op.Lock()
	defer p.op.Unlock()
	_, err := p.attempt(ctx, func(ctx context.Context) (err error) {
		p.conn, err = p.manager.Join(ctx, p.community, channelID, fluxervoice.Options{})
		return err
	})
	return err
}

// move moves the bot to another voice channel. A refused move leaves it
// where it is. Once asked for, it isn't given up when ctx ends.
func (p *place) move(ctx context.Context, channelID string) error {
	p.op.Lock()
	defer p.op.Unlock()
	if p.conn == nil {
		return errNotConnected
	}
	p.mu.Lock()
	out, there := p.connID == "", p.channelID == channelID
	p.passing = !out && !there
	p.mu.Unlock()
	if out {
		return errNotConnected
	}
	if there {
		return nil
	}
	granted, err := p.attempt(context.WithoutCancel(ctx), func(ctx context.Context) error {
		return p.conn.Move(ctx, channelID)
	})
	if err == nil {
		return nil
	}
	p.mu.Lock()
	p.passing = false
	p.mu.Unlock()
	if granted {
		// Out of the old channel, but not in the new one.
		p.lost(err)
	}
	return err
}

// attempt runs f, a join or move, and waits until the gateway reports the bot
// in the channel: until then Fluxer ignores a move without a word. It gives up
// when it is refused or takes too long, and reports whether the gateway
// allowed it.
func (p *place) attempt(ctx context.Context, f func(context.Context) error) (granted bool, err error) {
	ctx, cancel := context.WithCancelCause(context.WithValue(ctx, inAttempt{}, true))
	defer cancel(nil)
	ctx, stop := context.WithTimeoutCause(ctx, joinTimeout, errTooSlow)
	defer stop()
	c := &change{cancel: cancel, arrived: make(chan struct{}, 1)}
	p.mu.Lock()
	if p.leaving {
		p.mu.Unlock()
		return false, errNotConnected
	}
	p.change = c
	p.mu.Unlock()

	err = f(ctx)
	if err == nil {
		select {
		case <-c.arrived:
		case <-ctx.Done():
			err = ctx.Err()
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.change = nil
	if cause := context.Cause(ctx); err != nil && cause != nil {
		err = cause
	}
	return c.granted, err
}

// leave takes the bot out of voice and waits until the gateway says it is,
// so that no ghost stays in the channel. It must be called once.
func (p *place) leave(ctx context.Context) error {
	ctx, stop := context.WithTimeout(ctx, leaveTimeout)
	defer stop()
	p.mu.Lock()
	p.leaving = true
	if p.change != nil {
		p.change.cancel(errLeaving)
	}
	p.mu.Unlock()
	p.op.Lock()
	defer p.op.Unlock()
	p.conn = nil
	defer p.manager.Close()

	p.mu.Lock()
	connID := p.connID
	p.mu.Unlock()
	if connID == "" {
		return nil
	}
	for {
		err := p.gateway.UpdateVoiceState(ctx, fluxer.VoiceStateCommand{GuildID: p.community, ConnectionID: connID})
		if err == nil {
			break
		}
		if !errors.Is(err, fluxer.ErrNotConnected) {
			return err
		}
		select {
		case <-time.After(leaveRetry):
		case <-ctx.Done():
			return err
		}
	}
	select {
	case <-p.left:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
