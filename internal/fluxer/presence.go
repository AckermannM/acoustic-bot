package fluxer

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/invaliduser231/fluxer-go"
)

// lookUpSize is how many members Fluxer looks up at once.
const lookUpSize = 100

// presence is who is in which voice channel of the Session's community.
type presence struct {
	community string

	mu sync.Mutex
	// self is the bot account's user ID.
	self string
	// devices are the connections to voice, the bot's own left out, by
	// connection ID: someone can be in voice with several devices.
	devices map[string]device
	// people is what is known about whoever has been in voice, by user ID.
	people map[string]person
	// moves counts the channels devices have entered.
	moves uint64
}

// device is one connection of someone to voice.
type device struct {
	userID, channelID string
	// entered is the value of moves when it entered its channel.
	entered uint64
}

// person is someone in the community, a bot too.
type person struct {
	name string
	bot  bool
	// known is set once Fluxer has said more than the ID and the nickname.
	known bool
}

func newPresence(community string) *presence {
	return &presence{community: community, devices: map[string]device{}, people: map[string]person{}}
}

// listen keeps p up to date with the events on r. It calls changed when
// someone came, left or changed channel, and lookUp with the IDs of those in
// voice of whom Fluxer said no more than that; neither may block. The answer
// to lookUp arrives as an event.
func (p *presence) listen(r *fluxer.Router, changed func(), lookUp func(userIDs []string)) {
	fluxer.On(r, func(e *fluxer.Ready) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.self = e.User.ID
	})
	// update runs f under p.mu, for an event of the guild with that ID.
	update := func(guildID string, f func()) {
		if guildID != p.community {
			return
		}
		p.mu.Lock()
		f()
		p.mu.Unlock()
		changed()
	}
	askForStrangers := func() {
		if ids := p.strangers(); len(ids) > 0 {
			lookUp(ids)
		}
	}
	fluxer.On(r, func(e *fluxer.GuildCreate) {
		update(e.ID, func() {
			for _, m := range e.Members {
				p.know(m)
			}
			// It comes again after an outage, whole each time.
			clear(p.devices)
			for _, s := range e.VoiceStates {
				p.put(s)
			}
		})
		askForStrangers()
	})
	// An answer may have been lost with the connection.
	fluxer.On(r, func(*fluxer.Resumed) { askForStrangers() })
	fluxer.On(r, func(e *fluxer.GuildMembersChunk) {
		update(e.GuildID, func() {
			for _, m := range e.Members {
				p.know(m)
			}
		})
	})
	fluxer.On(r, func(e *fluxer.VoiceStateUpdate) {
		update(e.GuildID, func() {
			if e.Member != nil {
				p.know(*e.Member)
			}
			p.put(e.VoiceState)
		})
	})
	fluxer.On(r, func(e *fluxer.GuildMemberRemove) {
		update(e.GuildID, func() {
			maps.DeleteFunc(p.devices, func(_ string, d device) bool { return d.userID == e.User.ID })
			delete(p.people, e.User.ID)
		})
	})
}

// know notes what m says about someone. p.mu is held.
func (p *presence) know(m fluxer.Member) {
	if m.User == nil {
		return
	}
	who := p.people[m.User.ID]
	who.name = cmp.Or(m.DisplayName(), who.name)
	// What follows READY names a member's user by the ID alone.
	if m.User.Username != "" {
		who.bot, who.known = m.User.Bot, true
	}
	p.people[m.User.ID] = who
}

// strangers returns the user IDs of those in voice nothing is known about.
func (p *presence) strangers() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var ids []string
	for _, d := range p.devices {
		if !p.people[d.userID].known && !slices.Contains(ids, d.userID) {
			ids = append(ids, d.userID)
		}
	}
	return ids
}

// put notes where a connection is now, "" being out of voice. p.mu is held.
func (p *presence) put(s fluxer.VoiceState) {
	if s.UserID == "" || s.UserID == p.self {
		return
	}
	id := cmp.Or(s.ConnectionID, s.UserID)
	if s.ChannelID == "" {
		delete(p.devices, id)
		return
	}
	d := p.devices[id]
	if d.channelID != s.ChannelID {
		p.moves++
		d.entered = p.moves
	}
	d.userID, d.channelID = s.UserID, s.ChannelID
	p.devices[id] = d
}

// clients returns who is in voice, once for each of their devices, whoever
// entered a channel last first. Of the connections in talking, those in the
// channel here talk.
func (p *presence) clients(here string, talking []string) []voice.Client {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := slices.SortedFunc(maps.Keys(p.devices), func(a, b string) int {
		return cmp.Compare(p.devices[b].entered, p.devices[a].entered)
	})
	out := make([]voice.Client, len(ids))
	for i, id := range ids {
		d := p.devices[id]
		who := p.people[d.userID]
		out[i] = voice.Client{ID: d.userID, UID: d.userID, Nickname: who.name, ChannelID: d.channelID, Bot: who.bot,
			Talking: d.channelID == here && slices.Contains(talking, id)}
	}
	return out
}

// Clients returns who is in the community's voice channels. As with the
// sender of a message, a client's ID is the account's, not a connection's:
// someone with two devices in voice is there twice, the device that entered a
// channel last first. Who talks is known only of the Session's own channel.
func (s *session) Clients() []voice.Client { return s.presence.clients(s.place.talking()) }

// lookUp asks the gateway for the members with those user IDs, without
// waiting for it.
func (s *session) lookUp(userIDs []string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), memberTimeout)
		defer cancel()
		for ids := range slices.Chunk(userIDs, lookUpSize) {
			err := s.gateway.RequestGuildMembers(ctx, fluxer.RequestMembers{GuildID: s.community.id, UserIDs: ids, Limit: len(ids)})
			if err != nil && !s.ended() {
				s.log.Warn("couldn't ask who is in voice; a bot there may count as a person", "err", err)
				return
			}
		}
	}()
}

func (s *session) Changes() <-chan struct{} { return s.changes }

// changed signals a change, unless one already waits or the Session ended.
func (s *session) changed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return
	}
	select {
	case s.changes <- struct{}{}:
	default:
	}
}
