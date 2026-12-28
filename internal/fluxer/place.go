package fluxer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/invaliduser231/fluxer-go"
	fluxervoice "github.com/invaliduser231/fluxer-go/voice"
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
)

var (
	errTooSlow = errors.New("the Voice server didn't let the bot into the voice channel in time")
	// errLeaving cancels a join or move when the Session ends.
	errLeaving = errors.New("the Session is ending")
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
	module *fluxer.Router
	// moved is called when the bot is in another channel, lost when it is
	// out of voice without having left. Neither may block.
	moved func()
	lost  func(error)

	// op is held while joining, moving or leaving, and guards conn.
	op   sync.Mutex
	conn *fluxervoice.Conn

	mu sync.Mutex
	// channelID is the channel the bot is in, and connID its connection to
	// voice, "" while it has none.
	channelID, connID string
	// token is the latest the gateway granted, and room the one joined with
	// it, nil until it is and once the bot is out of voice.
	token string
	room  Room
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

func newPlace(community string, gateway *fluxer.Session, join JoinRoom, events *fluxer.Router, moved func(), lost func(error)) *place {
	p := &place{community: community, gateway: gateway, module: fluxer.NewRouter(),
		moved: moved, lost: lost, left: make(chan struct{})}
	p.manager = fluxervoice.NewManager(gateway, p.module)
	p.manager.Connect = connector(p.enter(join))
	fluxer.On(events, p.onGrant)
	fluxer.On(events, p.onRefusal)
	fluxer.On(events, func(e *fluxer.VoiceStateUpdate) { p.onState(e.VoiceState) })
	return p
}

// enter wraps join so that p knows the room the bot is in.
func (p *place) enter(join JoinRoom) JoinRoom {
	return func(ctx context.Context, endpoint, token string, events RoomEvents) (Room, error) {
		room, err := join(ctx, endpoint, token, events)
		if err != nil {
			return nil, err
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		// Another grant may have come meanwhile, for another room.
		if token == p.token && !p.leaving {
			p.room = room
		}
		return room, nil
	}
}

// currentRoom returns the room the bot is in, or nil: outside voice, and from
// the moment the gateway lets it into another room until it has joined it.
func (p *place) currentRoom() Room {
	p.mu.Lock()
	defer p.mu.Unlock()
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
	p.connID = e.ConnectionID
	p.token, p.room = e.Token, nil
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
	p.mu.Lock()
	if p.connID == "" || s.ConnectionID != p.connID {
		p.mu.Unlock()
		return
	}
	if s.ChannelID != "" {
		moved := p.channelID != s.ChannelID
		p.channelID = s.ChannelID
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
		if moved {
			p.moved()
		}
		return
	}
	if p.passing {
		p.passing = false
		p.mu.Unlock()
		return
	}
	p.channelID, p.connID, p.room = "", "", nil
	leaving := p.leaving
	if leaving {
		close(p.left)
	}
	p.mu.Unlock()
	if !leaving {
		p.lost(errLeftVoice)
	}
}

// channel returns the ID of the channel the bot is in, or "".
func (p *place) channel() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.channelID
}

// join joins the voice channel with that ID, from outside voice.
func (p *place) join(ctx context.Context, channelID string) error {
	p.op.Lock()
	defer p.op.Unlock()
	_, err := p.attempt(ctx, func(ctx context.Context) (err error) {
		p.conn, err = p.manager.Join(ctx, p.community, channelID, fluxervoice.Options{
			OnDisconnect: func(reason string) { p.lost(fmt.Errorf("lost the voice connection: %s", reason)) },
		})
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
	if p.channel() == channelID {
		return nil
	}
	p.mu.Lock()
	p.passing = true
	p.mu.Unlock()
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
	ctx, cancel := context.WithCancelCause(ctx)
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
	p.leaving, p.room = true, nil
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
