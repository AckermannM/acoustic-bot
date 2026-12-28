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
	// changed is called after the channels changed.
	changed func()

	mu       sync.Mutex
	known    bool
	channels map[string]fluxer.Channel
}

func newCommunity(id string, changed func()) *community {
	return &community{id: id, loaded: make(chan struct{}), changed: changed, channels: map[string]fluxer.Channel{}}
}

// listen keeps c up to date with the events on r.
func (c *community) listen(r *fluxer.Router) {
	fluxer.On(r, func(e *fluxer.GuildCreate) {
		if e.ID != c.id {
			return
		}
		defer c.changed()
		c.mu.Lock()
		defer c.mu.Unlock()
		// It comes again after an outage, whole each time.
		clear(c.channels)
		for _, ch := range e.Channels {
			c.channels[ch.ID] = ch
		}
		if !c.known {
			c.known = true
			close(c.loaded)
		}
	})
	fluxer.On(r, func(e *fluxer.ChannelCreate) { c.put(e.GuildID, e.Channel) })
	fluxer.On(r, func(e *fluxer.ChannelUpdate) { c.put(e.GuildID, e.Channel) })
	fluxer.On(r, func(e *fluxer.ChannelUpdateBulk) { c.put(e.GuildID, e.Channels...) })
	fluxer.On(r, func(e *fluxer.ChannelDelete) {
		if e.GuildID != c.id {
			return
		}
		defer c.changed()
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.channels, e.ID)
	})
}

func (c *community) put(guildID string, chs ...fluxer.Channel) {
	if guildID != c.id {
		return
	}
	defer c.changed()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ch := range chs {
		c.channels[ch.ID] = ch
	}
}

// voiceChannels returns the community's voice channels in the order Fluxer
// shows them.
func (c *community) voiceChannels() []voice.Channel {
	c.mu.Lock()
	defer c.mu.Unlock()
	return voiceChannels(slices.Collect(maps.Values(c.channels)))
}

// voiceChannel returns the voice channel with that ID.
func (c *community) voiceChannel(id string) (voice.Channel, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.channels[id]
	if !ok || ch.Type != fluxer.ChannelVoice {
		return voice.Channel{}, false
	}
	return describe(ch, c.channels[ch.ParentID]), true
}

// voiceChannels picks the voice channels from all channels of a community,
// in the order Fluxer shows them: those outside a category first, then
// category by category.
func voiceChannels(all []fluxer.Channel) []voice.Channel {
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
		out[i] = describe(ch, byID[ch.ParentID])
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
func describe(ch, category fluxer.Channel) voice.Channel {
	out := voice.Channel{ID: ch.ID, Name: ch.Name, Path: ch.Name, Bitrate: cmp.Or(ch.Bitrate, defaultBitrate)}
	if category.Name != "" {
		out.Path = category.Name + "/" + ch.Name
	}
	return out
}
