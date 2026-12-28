package fluxer

import (
	"cmp"
	"maps"
	"slices"
	"sync"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/invaliduser231/fluxer-go"
)

// defaultBitrate is that of a voice channel that has none set, in bit/s.
const defaultBitrate = 64_000

// community is what the gateway says about the Session's community.
type community struct {
	id string
	// loaded is closed once the community is known.
	loaded chan struct{}

	mu       sync.Mutex
	known    bool
	channels map[string]fluxer.Channel
	access   access
}

// access is what decides what the bot account may do in a community.
type access struct {
	// communityID is the community's ID.
	communityID string
	// owner is the ID of the community's owner, and roles its roles by ID.
	owner string
	roles map[string]fluxer.Role
	// self is the bot account's user ID, and mine the IDs of its roles; nil
	// while they aren't known.
	self string
	mine []string
	// nickname is the bot account's in the community, "" for none.
	nickname string
}

func newCommunity(id string) *community {
	return &community{id: id, loaded: make(chan struct{}), channels: map[string]fluxer.Channel{},
		access: access{communityID: id, roles: map[string]fluxer.Role{}}}
}

// listen keeps c up to date with the events on r. It calls changed when
// something about the channels did, and removed when the bot account is no
// longer in the community; neither may block.
func (c *community) listen(r *fluxer.Router, changed func(), removed func(error)) {
	// update runs f under c.mu, for an event of the guild with that ID.
	update := func(guildID string, f func()) {
		if guildID != c.id {
			return
		}
		c.mu.Lock()
		f()
		c.mu.Unlock()
		changed()
	}
	fluxer.On(r, func(e *fluxer.Ready) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.access.self = e.User.ID
	})
	fluxer.On(r, func(e *fluxer.GuildCreate) {
		update(e.ID, func() {
			// It comes again after an outage, whole each time.
			clear(c.channels)
			for _, ch := range e.Channels {
				c.channels[ch.ID] = ch
			}
			c.access.owner = e.Properties.OwnerID
			c.access.setRoles(e.Roles)
			for _, m := range e.Members {
				c.access.setMember(m)
			}
			if !c.known {
				c.known = true
				close(c.loaded)
			}
		})
	})
	fluxer.On(r, func(e *fluxer.GuildDelete) {
		if e.ID == c.id && !e.Unavailable {
			removed(errNotAMember)
		}
	})
	fluxer.On(r, func(e *fluxer.GuildUpdate) { update(e.ID, func() { c.access.owner = e.OwnerID }) })
	fluxer.On(r, func(e *fluxer.GuildMemberUpdate) { update(e.GuildID, func() { c.access.setMember(e.Member) }) })
	putRoles := func(guildID string, roles ...fluxer.Role) {
		update(guildID, func() {
			for _, role := range roles {
				c.access.roles[role.ID] = role
			}
		})
	}
	fluxer.On(r, func(e *fluxer.GuildRoleCreate) { putRoles(e.GuildID, e.Role) })
	fluxer.On(r, func(e *fluxer.GuildRoleUpdate) { putRoles(e.GuildID, e.Role) })
	fluxer.On(r, func(e *fluxer.GuildRoleUpdateBulk) { putRoles(e.GuildID, e.Roles...) })
	fluxer.On(r, func(e *fluxer.GuildRoleDelete) {
		update(e.GuildID, func() { delete(c.access.roles, e.RoleID) })
	})
	putChannels := func(guildID string, chs ...fluxer.Channel) {
		update(guildID, func() {
			for _, ch := range chs {
				c.channels[ch.ID] = ch
			}
		})
	}
	fluxer.On(r, func(e *fluxer.ChannelCreate) { putChannels(e.GuildID, e.Channel) })
	fluxer.On(r, func(e *fluxer.ChannelUpdate) { putChannels(e.GuildID, e.Channel) })
	fluxer.On(r, func(e *fluxer.ChannelUpdateBulk) { putChannels(e.GuildID, e.Channels...) })
	fluxer.On(r, func(e *fluxer.ChannelDelete) {
		update(e.GuildID, func() { delete(c.channels, e.ID) })
	})
}

func (a *access) setRoles(roles []fluxer.Role) {
	clear(a.roles)
	for _, role := range roles {
		a.roles[role.ID] = role
	}
}

// setMember notes the bot account's roles if m is its membership.
func (a *access) setMember(m fluxer.Member) {
	if m.User != nil && m.User.ID == a.self {
		a.mine = append([]string{}, m.Roles...)
		a.nickname = nicknameOf(m)
	}
}

// nicknameOf returns a member's nickname, "" for none.
func nicknameOf(m fluxer.Member) string {
	if m.Nick == nil {
		return ""
	}
	return *m.Nick
}

// guild returns the community as fluxer-go works out permissions with it.
func (a *access) guild() fluxer.Guild {
	return fluxer.Guild{ID: a.communityID, OwnerID: a.owner, Roles: slices.Collect(maps.Values(a.roles))}
}

// limits says why the bot account can't join the voice channel ch, and why
// nobody would hear it there; "" for what nothing is known to stop.
func (a *access) limits(ch fluxer.Channel) (unavailable, silenced string) {
	if ch.RTCP2P {
		unavailable = reasonPeerToPeer
	}
	if a.mine == nil {
		return unavailable, ""
	}
	may := fluxer.ChannelPermissions(a.guild(), a.self, a.mine, ch)
	if !may.Has(fluxer.PermViewChannel) || !may.Has(fluxer.PermConnect) {
		unavailable = cmp.Or(unavailable, reasonMayNotJoin)
	}
	if !may.Has(fluxer.PermSpeak) {
		silenced = reasonMayNotTalk
	}
	return unavailable, silenced
}

// self returns the bot account's user ID, "" before the gateway has said it.
func (c *community) self() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.access.self
}

// nickname returns the bot account's nickname in the community, "" for none,
// and whether it may change it.
func (c *community) nickname() (nickname string, mayChange bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := &c.access
	if a.mine == nil {
		return a.nickname, false
	}
	return a.nickname, fluxer.BasePermissions(a.guild(), a.self, a.mine).Has(fluxer.PermChangeNickname)
}

// voiceChannels returns the community's voice channels in the order Fluxer
// shows them.
func (c *community) voiceChannels() []voice.Channel {
	c.mu.Lock()
	defer c.mu.Unlock()
	return voiceChannels(&c.access, slices.Collect(maps.Values(c.channels)))
}

// voiceChannel returns the voice channel with that ID.
func (c *community) voiceChannel(id string) (voice.Channel, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.channels[id]
	if !ok || ch.Type != fluxer.ChannelVoice {
		return voice.Channel{}, false
	}
	return describe(&c.access, ch, c.channels[ch.ParentID]), true
}

// barred says why the bot can't join the channel with that ID, or "".
func (c *community) barred(id string) string {
	ch, ok := c.voiceChannel(id)
	if !ok {
		return "the community no longer has it"
	}
	return ch.Unavailable
}

// voiceChannels picks the voice channels from all channels of a community in
// which the bot account has access a, in the order Fluxer shows them: those
// outside a category first, then category by category.
func voiceChannels(a *access, all []fluxer.Channel) []voice.Channel {
	byID := make(map[string]fluxer.Channel, len(all))
	for _, ch := range all {
		byID[ch.ID] = ch
	}
	chs := slices.DeleteFunc(slices.Clone(all), func(ch fluxer.Channel) bool { return ch.Type != fluxer.ChannelVoice })
	slices.SortFunc(chs, func(a, b fluxer.Channel) int {
		return cmp.Or(byPosition(byID[a.ParentID], byID[b.ParentID]), byPosition(a, b))
	})
	out := make([]voice.Channel, len(chs))
	for i, ch := range chs {
		out[i] = describe(a, ch, byID[ch.ParentID])
	}
	return out
}

func byPosition(a, b fluxer.Channel) int {
	return cmp.Or(
		cmp.Compare(min(len(a.ID), 1), min(len(b.ID), 1)), // no category first
		cmp.Compare(a.Position, b.Position),
		fluxer.CompareSnowflakes(a.ID, b.ID),
	)
}

// describe returns a voice channel as the voice seam has it. Its category, if
// any, is part of the path but no channel one could join.
func describe(a *access, ch, category fluxer.Channel) voice.Channel {
	out := voice.Channel{ID: ch.ID, Name: ch.Name, Path: ch.Name, Bitrate: cmp.Or(ch.Bitrate, defaultBitrate)}
	out.Unavailable, out.Silenced = a.limits(ch)
	if category.Name != "" {
		out.Path = category.Name + "/" + ch.Name
	}
	return out
}
