package fluxerfake

import (
	"encoding/json"
	"net/http"
	"slices"

	fluxergo "github.com/invaliduser231/fluxer-go"
	"github.com/invaliduser231/fluxer-go/fluxertest"
)

// CustomStatuses returns every custom status the bot account has set, in
// order, "" for each time it cleared it.
func (s *Server) CustomStatuses() []string {
	out := []string{}
	for _, raw := range s.API.Commands(3) {
		var p struct {
			CustomStatus json.RawMessage `json:"custom_status"`
		}
		_ = json.Unmarshal(raw, &p)
		var custom struct {
			Text string `json:"text"`
		}
		switch _ = json.Unmarshal(p.CustomStatus, &custom); {
		case len(p.CustomStatus) == 0:
			// Without the key, Fluxer keeps the status there is.
		case string(p.CustomStatus) == "null":
			out = append(out, "")
		default:
			out = append(out, custom.Text)
		}
	}
	return out
}

// Nickname returns the bot account's nickname in a community, "" for none.
func (s *Server) Nickname(community string) string {
	m, _ := s.API.GuildMember(community, BotID)
	if m.Nick == nil {
		return ""
	}
	return *m.Nick
}

// AllowNicknames sets whether everyone in a community may change their own
// nickname, which they may at first, and tells the bot.
func (s *Server) AllowNicknames(community string, allowed bool) {
	g := s.API.Guild(community)
	g.Roles = slices.Clone(g.Roles)
	for i := range g.Roles {
		g.Roles[i].Permissions &^= fluxergo.PermChangeNickname
		if allowed {
			g.Roles[i].Permissions |= fluxergo.PermChangeNickname
		}
	}
	s.API.AddGuild(g)
	for _, role := range g.Roles {
		s.API.Dispatch("GUILD_ROLE_UPDATE", fluxergo.GuildRoleUpdate{GuildID: community, Role: role})
	}
}

// OwnMemberRoute is the route on which the bot account changes its nickname,
// for the failures of API.
const OwnMemberRoute = "PATCH /v1/guilds/{guild}/members/@me"

// serveOwnMember lets the bot account change its nickname. As on a real
// installation, a nickname it may not change stays as it is, without an
// error.
func (s *Server) serveOwnMember() {
	s.API.Handle(OwnMemberRoute, func(w http.ResponseWriter, r *http.Request) {
		community := r.PathValue("guild")
		m, _ := s.API.GuildMember(community, BotID)
		var edit fluxergo.MemberEdit
		_ = json.NewDecoder(r.Body).Decode(&edit)
		mayChange := slices.ContainsFunc(s.API.Guild(community).Roles, func(role fluxergo.Role) bool {
			return role.Permissions.Has(fluxergo.PermChangeNickname)
		})
		if edit.Nick != nil && mayChange {
			m.Nick = edit.Nick
			s.API.AddMember(community, m)
		}
		fluxertest.WriteJSON(w, m)
	})
}
