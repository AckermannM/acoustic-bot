package fluxer

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/invaliduser231/fluxer-go"
)

const (
	// messageBuffer is how many chat messages wait to be answered, and how
	// many direct messages wait to be delivered.
	messageBuffer = 32
	// memberTimeout bounds asking whether someone is in the community.
	memberTimeout = 10 * time.Second
)

// errNoNowPlaying fails what would show what is playing: that isn't
// supported yet.
var errNoNowPlaying = errors.New("showing what is playing isn't supported on Fluxer yet")

// chat is what people write to the bot, directly or in the text chat of the
// voice channel it is in.
type chat struct {
	// direct holds the direct messages whose sender isn't known to be in the
	// community yet.
	direct   chan voice.Message
	messages chan voice.Message
}

func newChat() chat {
	return chat{direct: make(chan voice.Message, messageBuffer), messages: make(chan voice.Message, messageBuffer)}
}

// listenToChat delivers what the bot should read of the events on r.
func (s *session) listenToChat(r *fluxer.Router) {
	// Only the gateway's goroutine uses it.
	var self string
	fluxer.On(r, func(e *fluxer.Ready) { self = e.User.ID })
	fluxer.On(r, func(e *fluxer.MessageCreate) {
		if e.Author.ID == self || e.Author.Bot || e.WebhookID != "" ||
			e.Type != fluxer.MessageDefault && e.Type != fluxer.MessageReply {
			return
		}
		m := voice.Message{Text: e.Content, ChannelID: e.ChannelID,
			From: voice.Speaker{ID: e.Author.ID, UID: e.Author.ID, Nickname: e.Author.DisplayName()}}
		switch {
		case e.GuildID == "" && e.ChannelType == fluxer.ChannelDM:
			m.Private = true
			select {
			case s.chat.direct <- m:
			default:
				s.log.Warn("too many direct messages on Fluxer, one is ignored")
			}
		case e.GuildID == s.community.id && e.ChannelID == s.place.channel():
			if e.Member != nil {
				m.From.Nickname = cmp.Or(e.Member.DisplayName(), m.From.Nickname)
			}
			s.deliver(m)
		}
	})
}

// readDirectMessages delivers the direct messages from people in the
// Session's community, until the Session ends. Others can write to the bot
// account too, such as from another community it is in, but they aren't on
// this Voice server and so not even its Guests.
func (s *session) readDirectMessages() {
	for {
		select {
		case m := <-s.chat.direct:
			member, err := s.member(m.From.ID)
			if refused, ok := errors.AsType[*fluxer.APIError](err); ok && refused.Status == http.StatusNotFound {
				s.log.Debug("ignored a direct message from outside the community")
				continue
			}
			if err != nil {
				s.log.Warn("couldn't look up who sent a direct message, it is ignored", "err", err)
				continue
			}
			m.From.Nickname = cmp.Or(member.DisplayName(), m.From.Nickname)
			s.deliver(m)
		case <-s.done:
			return
		}
	}
}

// member returns someone in the Session's community.
func (s *session) member(userID string) (*fluxer.Member, error) {
	ctx, cancel := context.WithTimeout(context.Background(), memberTimeout)
	defer cancel()
	return s.client.Member(ctx, s.community.id, userID)
}

// deliver hands m to whoever reads Messages, unless too many wait already.
func (s *session) deliver(m voice.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return
	}
	select {
	case s.chat.messages <- m:
	default:
		s.log.Warn("too many chat messages on Fluxer, one is ignored")
	}
}

func (s *session) Messages() <-chan voice.Message { return s.chat.messages }

func (s *session) Reply(ctx context.Context, m voice.Message, text string) error {
	channel := m.ChannelID
	switch {
	case channel != "":
	case m.Private:
		dm, err := s.client.CreateDM(ctx, m.From.ID)
		if err != nil {
			return fmt.Errorf("open a direct message: %w", err)
		}
		channel = dm.ID
	default:
		channel = s.place.channel()
	}
	return s.write(ctx, channel, text)
}

// write sends text as it is to a channel's chat or as a direct message. It
// notifies nobody it mentions and shows no previews of links.
func (s *session) write(ctx context.Context, channelID, text string) error {
	if s.ended() || channelID == "" {
		return errNotConnected
	}
	_, err := s.client.SendMessage(ctx, channelID, fluxer.MessageSend{
		Content: plain(text),
		// An empty list, as none at all would allow every mention.
		AllowedMentions: &fluxer.AllowedMentions{Parse: []string{}},
		Flags:           fluxer.FlagSuppressEmbeds,
	})
	return err
}

func (s *session) SendChannelMessage(context.Context, string) error { return errNoNowPlaying }

func (s *session) SetDescription(context.Context, string) error { return errNoNowPlaying }
