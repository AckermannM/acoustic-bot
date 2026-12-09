package access

import "slices"

// Scope is one kind of call a Companion App grant admits (PRD 5.2). Each
// /api/v1 route declares the Scope, if any, that admits a token to it. A
// token's rights are its User's Permissions at the time of the request,
// cut down to what its Scopes admit.
type Scope string

// The Scopes.
const (
	// ScopeSoundsRead lists the Sounds.
	ScopeSoundsRead Scope = "sounds:read"
	// ScopeSoundsPlay plays and stops a Sound.
	ScopeSoundsPlay Scope = "sounds:play"
	// ScopePlaybackRead lists the Instances and reads one's status and
	// Queue.
	ScopePlaybackRead Scope = "playback:read"
	// ScopePlaybackControl pauses, resumes, skips, seeks, sets repeat and
	// volume, and queues Library Tracks.
	ScopePlaybackControl Scope = "playback:control"
)

var scopes = []Scope{ScopeSoundsRead, ScopeSoundsPlay, ScopePlaybackRead, ScopePlaybackControl}

// admits are the Permissions a token with the Scope may use: the ones
// its routes check. A route still asks for its Scope, so sounds:read
// doesn't play a Sound although it uses play a Sound to list them.
var admits = map[Scope][]Permission{
	ScopeSoundsRead:      {PlaySound, ManageSounds},
	ScopeSoundsPlay:      {PlaySound},
	ScopePlaybackRead:    nil,
	ScopePlaybackControl: {PlaybackControl},
}

// Scopes returns every Scope, in the PRD's order.
func Scopes() []Scope { return slices.Clone(scopes) }

// ValidScope reports whether s is a Scope.
func ValidScope(s Scope) bool { return slices.Contains(scopes, s) }

// OrderedScopes returns the Scopes in ss, once each, in the PRD's order.
// Names that aren't Scopes are dropped.
func OrderedScopes(ss []Scope) []Scope {
	out := []Scope{}
	for _, s := range scopes {
		if slices.Contains(ss, s) {
			out = append(out, s)
		}
	}
	return out
}

// Admitted returns the Permissions of s that the Scopes ss admit.
func (s Set) Admitted(ss []Scope) Set {
	var out Set
	for _, sc := range ss {
		out.add(admits[sc], s.Has)
	}
	return out
}
