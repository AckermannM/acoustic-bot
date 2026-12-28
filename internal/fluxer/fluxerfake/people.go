package fluxerfake

import (
	"slices"

	fluxergo "github.com/invaliduser231/fluxer-go"
)

// connectionID is the ID of the connection to voice of someone's device.
func connectionID(person, device string) string { return person + "-" + device }

// EnterVoice puts a device of someone added with AddPerson in a voice
// channel, or moves it there. Like a real installation, it reports a device
// that moves out of voice first.
func (s *Server) EnterVoice(community, channel, person, device string) {
	s.LeaveVoice(person, device)
	state := fluxergo.VoiceState{GuildID: community, ChannelID: channel, UserID: person, ConnectionID: connectionID(person, device)}
	if m, ok := s.API.GuildMember(community, person); ok {
		state.Member = &m
	}
	s.mu.Lock()
	s.people = append(s.people, state)
	s.mu.Unlock()
	s.API.Dispatch("VOICE_STATE_UPDATE", state)
}

// LeaveVoice takes a device out of voice, if it is there.
func (s *Server) LeaveVoice(person, device string) {
	s.mu.Lock()
	i := slices.IndexFunc(s.people, func(v fluxergo.VoiceState) bool { return v.ConnectionID == connectionID(person, device) })
	if i < 0 {
		s.mu.Unlock()
		return
	}
	state := s.people[i]
	s.people = slices.Delete(s.people, i, i+1)
	s.mu.Unlock()
	state.ChannelID = ""
	s.API.Dispatch("VOICE_STATE_UPDATE", state)
}

// RemovePerson takes someone out of the community, as a kick does.
func (s *Server) RemovePerson(community, person string) {
	s.mu.Lock()
	s.people = slices.DeleteFunc(s.people, func(v fluxergo.VoiceState) bool {
		return v.GuildID == community && v.UserID == person
	})
	s.mu.Unlock()
	s.API.Dispatch("GUILD_MEMBER_REMOVE", fluxergo.GuildMemberRemove{GuildID: community, User: fluxergo.User{ID: person}})
}

// peopleIn returns the voice states of the people in a community, and their
// members, as GUILD_CREATE has them: the states name no member, and of whose
// the members are, only the ID is given.
func (s *Server) peopleIn(community string) ([]fluxergo.VoiceState, []fluxergo.Member) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var states []fluxergo.VoiceState
	var members []fluxergo.Member
	for _, v := range s.people {
		if v.GuildID != community {
			continue
		}
		if v.Member != nil {
			m := *v.Member
			m.User = &fluxergo.User{ID: v.UserID}
			members = append(members, m)
		}
		v.Member = nil
		states = append(states, v)
	}
	return states, members
}
