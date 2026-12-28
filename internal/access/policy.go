package access

import (
	"slices"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// Role is a named set of Permissions handed out through Grants. A shipped
// Role (Admin, Curator, Listener, Guest) has a non-empty Shipped key; it can be
// edited but not deleted.
type Role struct {
	ID          int64
	Name        string
	Shipped     string
	Permissions []Permission
}

// SubjectKind is what a Grant gives its Role to.
type SubjectKind string

const (
	SubjectUser        SubjectKind = "user"
	SubjectServerGroup SubjectKind = "serverGroup"
	SubjectGuests      SubjectKind = "guests"
)

// Subject is who a Grant gives its Role to: a User, a TS server group on
// one Voice server, or the Guests.
type Subject struct {
	Kind SubjectKind
	// User is set for SubjectUser.
	User int64
	// Platform, VoiceServer and ServerGroup are set for SubjectServerGroup:
	// the Voice server is one on that Voice platform.
	Platform    voice.PlatformID
	VoiceServer string
	ServerGroup int64
}

// Grant gives a Role to a Subject, Host-wide (Instance 0) or for one
// Instance.
type Grant struct {
	ID       int64
	Role     int64
	Subject  Subject
	Instance int64
}

// Policy is every Role and Grant on the Host.
type Policy struct {
	Roles  []Role
	Grants []Grant
}

// Instance is the Instance Permissions are asked about.
type Instance struct {
	ID int64
	// Platform is its Voice platform.
	Platform voice.PlatformID
	// VoiceServer is the address of the Voice server it connects to.
	VoiceServer string
}

// Host returns the Permissions who holds on the Host, outside any
// Instance: an Owner's every Permission, or the union of the User's
// Host-wide Grants. Server groups and Guests exist only on a Voice server,
// so their Grants count only on an Instance.
func (p Policy) Host(who Principal) Set {
	if who.Owner {
		return Set{all: true}
	}
	s := Set{}
	for _, g := range p.Grants {
		if g.Instance == 0 && g.Subject.Kind == SubjectUser && who.User != 0 && g.Subject.User == who.User {
			s.add(p.role(g.Role), nil)
		}
	}
	return s
}

// On returns the Permissions who holds on in: an Owner's every Permission,
// or the union of the Host-wide Grants and in's Grants that apply to who.
// An Instance-scoped Grant confers only its Role's Instance-level
// Permissions. Someone who is neither a recognised User nor covered by a
// server-group Grant is a Guest and gets the Guests' Grants.
func (p Policy) On(who Principal, in Instance) Set {
	if who.Owner {
		return Set{all: true}
	}
	var applying []Grant
	guest := who.User == 0
	for _, g := range p.Grants {
		if g.Instance != 0 && g.Instance != in.ID {
			continue
		}
		applying = append(applying, g)
		if g.Subject.Kind == SubjectServerGroup && g.Subject.covers(who, in) {
			guest = false
		}
	}
	s := Set{}
	for _, g := range applying {
		applies := g.Subject.covers(who, in) || (guest && g.Subject.Kind == SubjectGuests)
		if !applies {
			continue
		}
		var keep func(Permission) bool
		if g.Instance != 0 {
			keep = InstanceLevel
		}
		s.add(p.role(g.Role), keep)
	}
	return s
}

func (p Policy) role(id int64) []Permission {
	for _, r := range p.Roles {
		if r.ID == id {
			return r.Permissions
		}
	}
	return nil
}

// covers reports whether the Subject names who on in. Guests are left to
// On, which alone knows whether who is one.
func (sub Subject) covers(who Principal, in Instance) bool {
	switch sub.Kind {
	case SubjectUser:
		return who.User != 0 && sub.User == who.User
	case SubjectServerGroup:
		return sub.VoiceServer != "" && sub.Platform == in.Platform &&
			SameVoiceServer(in.Platform, sub.VoiceServer, in.VoiceServer) &&
			slices.Contains(who.ServerGroups, sub.ServerGroup)
	}
	return false
}

// SameVoiceServer reports whether two addresses name the same Voice server
// on platform: host names compare without case, and a missing port is the
// platform's default.
func SameVoiceServer(platform voice.PlatformID, a, b string) bool {
	return platform.NormaliseAddress(a) == platform.NormaliseAddress(b)
}
