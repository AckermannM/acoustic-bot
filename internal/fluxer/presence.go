package fluxer

import (
	"cmp"
	"maps"
	"slices"
	"sync"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/invaliduser231/fluxer-go"
)

// presence is who is in which voice channel of the Session's community.
type presence struct {
	community string

	mu sync.Mutex
	// self is the bot account's user ID.
	self string
	// devices are the connections to voice, the bot's own left out, by
	// connection ID: someone can be in voice with several devices.
	devices map[string]device
	// moves counts the channels devices have entered.
	moves uint64
}

// device is one connection of someone to voice.
type device struct {
	client voice.Client
	// entered is the value of moves when it entered its channel.
	entered uint64
}

func newPresence(community string) *presence {
	return &presence{community: community, devices: map[string]device{}}
}

// listen keeps p up to date with the events on r and calls changed, which
// must not block, when someone came, left or changed channel.
func (p *presence) listen(r *fluxer.Router, changed func()) {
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
	fluxer.On(r, func(e *fluxer.GuildCreate) {
		update(e.ID, func() {
			names := map[string]string{}
			for _, m := range e.Members {
				if m.User != nil {
					names[m.User.ID] = m.DisplayName()
				}
			}
			// It comes again after an outage, whole each time.
			clear(p.devices)
			for _, s := range e.VoiceStates {
				p.put(s, names[s.UserID])
			}
		})
	})
	fluxer.On(r, func(e *fluxer.VoiceStateUpdate) {
		update(e.GuildID, func() {
			name := ""
			if e.Member != nil {
				name = e.Member.DisplayName()
			}
			p.put(e.VoiceState, name)
		})
	})
	fluxer.On(r, func(e *fluxer.GuildMemberRemove) {
		update(e.GuildID, func() {
			maps.DeleteFunc(p.devices, func(_ string, d device) bool { return d.client.UID == e.User.ID })
		})
	})
}

// put notes where a connection is now, "" being out of voice. p.mu is held.
func (p *presence) put(s fluxer.VoiceState, name string) {
	if s.UserID == "" || s.UserID == p.self {
		return
	}
	id := cmp.Or(s.ConnectionID, s.UserID)
	if s.ChannelID == "" {
		delete(p.devices, id)
		return
	}
	d := p.devices[id]
	if d.client.ChannelID != s.ChannelID {
		p.moves++
		d.entered = p.moves
	}
	d.client = voice.Client{ID: s.UserID, UID: s.UserID, Nickname: cmp.Or(name, d.client.Nickname), ChannelID: s.ChannelID}
	p.devices[id] = d
}

// clients returns who is in voice, once for each of their devices, whoever
// entered a channel last first.
func (p *presence) clients() []voice.Client {
	p.mu.Lock()
	devices := slices.Collect(maps.Values(p.devices))
	p.mu.Unlock()
	slices.SortFunc(devices, func(a, b device) int { return cmp.Compare(b.entered, a.entered) })
	out := make([]voice.Client, len(devices))
	for i, d := range devices {
		out[i] = d.client
	}
	return out
}

// Clients returns the people in the community's voice channels. As with the
// sender of a message, a client's ID is the account's, not a connection's:
// someone with two devices in voice is there twice, the device that entered a
// channel last first. Nobody's Talking is known yet.
func (s *session) Clients() []voice.Client { return s.presence.clients() }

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
