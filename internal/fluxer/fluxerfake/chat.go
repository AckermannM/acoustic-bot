package fluxerfake

import (
	"encoding/json"
	"net/http"

	fluxergo "github.com/invaliduser231/fluxer-go"
	"github.com/invaliduser231/fluxer-go/fluxertest"
)

// AddPerson adds someone with that nickname, "" for none, to a community and
// returns their account.
func (s *Server) AddPerson(community, id, username, nickname string) fluxergo.User {
	return s.addMember(community, fluxergo.User{ID: id, Username: username}, nickname)
}

// AddBot adds another bot account to a community.
func (s *Server) AddBot(community, id, username string) {
	s.addMember(community, fluxergo.User{ID: id, Username: username, Bot: true}, "")
}

func (s *Server) addMember(community string, u fluxergo.User, nickname string) fluxergo.User {
	m := fluxergo.Member{User: &u, Roles: []string{}}
	if nickname != "" {
		m.Nick = &nickname
	}
	s.API.AddMember(community, m)
	return u
}

// DirectChannel is the ID of the channel for direct messages between the bot
// and someone.
func DirectChannel(user string) string { return "9" + user }

// serveDirectChannels lets the bot open a channel for direct messages.
func (s *Server) serveDirectChannels() {
	s.API.Handle("POST /v1/users/@me/channels", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Recipient string `json:"recipient_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		fluxertest.WriteJSON(w, fluxergo.Channel{ID: DirectChannel(body.Recipient), Type: fluxergo.ChannelDM})
	})
}

// Say delivers a message in a community's channel to the bot. As on a real
// installation, its member doesn't say whose it is.
func (s *Server) Say(community, channel string, from fluxergo.User, text string) {
	m := fluxergo.MessageCreate{ChannelType: fluxergo.ChannelVoice,
		Message: fluxergo.Message{ID: "1", GuildID: community, ChannelID: channel, Author: from, Content: text}}
	if member, ok := s.API.GuildMember(community, from.ID); ok {
		member.User = nil
		m.Member = &member
	}
	s.API.Dispatch("MESSAGE_CREATE", m)
}

// SayDirectly delivers a direct message to the bot.
func (s *Server) SayDirectly(from fluxergo.User, text string) {
	s.API.Dispatch("MESSAGE_CREATE", fluxergo.MessageCreate{ChannelType: fluxergo.ChannelDM,
		Message: fluxergo.Message{ID: "1", ChannelID: DirectChannel(from.ID), Author: from, Content: text}})
}
