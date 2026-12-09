// Package feature declares the Host's Feature switches (ADR-0004): Host
// settings that turn one optional feature off for everyone, Owners,
// Guests and Companion Apps included.
//
// A switch is on unless someone with edit Host settings turned it off, and
// the environment can force it either way over that saved choice. The rest
// of the Host asks Switches.On whether a feature is on.
//
// To add a switch, add its ID before count and its Switch to switches;
// config reads its variable, and the API and web UI list it, with its
// reason, from there. Then, as the feature needs: refuse its routes with
// need.when and its chat commands with Command.When; list its setup and
// the work dropped while it is off in the server's serving table; and add
// its key to FeatureKey in web/src/lib/features.ts to hide it in the web
// UI.
package feature

import (
	"fmt"
	"log/slog"
	"strings"
)

// ID names a Feature switch in code.
type ID int

// The Feature switches.
const (
	// PasswordReset is the self-service "forgot password" flow by email.
	// Reset links a User manager issues, and !reset in chat, are not part
	// of it.
	PasswordReset ID = iota
	// Egress is the residential Egress: pairing, sharing and using one.
	// Off, yt-dlp jobs go direct from the Host; pairings and shares are
	// kept.
	Egress
	// Streaming is playing links as Streams through yt-dlp. Saving the
	// Stream that plays to the Library belongs to downloading.
	Streaming
	// Downloads is saving links to the Library with yt-dlp: links,
	// playlists, the Stream that plays, and a Playlist's refresh.
	Downloads
	// Soundboard is playing and managing Sounds. Off, Sounds and their
	// blobs are kept, and the SinusBot importer still imports SFX Tracks
	// as Sounds.
	Soundboard
	// CompanionApps is authorising Companion Apps and their tokens. Off,
	// every request with a token is refused with 409, not 401, so apps
	// keep their pairing; grants are kept.
	CompanionApps

	count
)

// Switch describes one Feature switch.
type Switch struct {
	ID ID
	// Key is its stable name in the API and the database, such as
	// "password-reset".
	Key string
	// Name is what it turns on and off, in sentences and in the activity
	// log, such as "password reset by email".
	Name string
	// Description is the one line the Features card shows.
	Description string
	// Env is the environment variable that forces it.
	Env string
}

var switches = [count]Switch{
	PasswordReset: {
		Key:         "password-reset",
		Name:        "password reset by email",
		Description: "Anyone may ask for a link by email to reset a forgotten password.",
		Env:         "ACOUSTIC_BOT_PASSWORD_RESET_ENABLED",
	},
	Egress: {
		Key:         "egress",
		Name:        "Egresses",
		Description: "Users may pair Egresses at home, and links are fetched through them. Off, links are fetched from the Host; pairings are kept.",
		Env:         "ACOUSTIC_BOT_EGRESS_ENABLED",
	},
	Streaming: {
		Key:         "streaming",
		Name:        "streaming links",
		Description: "Links play as Streams through yt-dlp, without being added to the Library.",
		Env:         "ACOUSTIC_BOT_STREAMING_ENABLED",
	},
	Downloads: {
		Key:         "downloads",
		Name:        "downloading links",
		Description: "Links, playlists and the Stream that plays can be saved to the Library with yt-dlp.",
		Env:         "ACOUSTIC_BOT_DOWNLOADS_ENABLED",
	},
	Soundboard: {
		Key:         "soundboard",
		Name:        "the soundboard",
		Description: "Users may play short Sounds over the music, and Curators may upload them. Off, Sounds are kept.",
		Env:         "ACOUSTIC_BOT_SOUNDBOARD_ENABLED",
	},
	CompanionApps: {
		Key:         "companion-apps",
		Name:        "Companion Apps",
		Description: "Users may authorise apps such as a Stream Deck to act for them with a token. Off, tokens are refused and kept.",
		Env:         "ACOUSTIC_BOT_COMPANION_APPS_ENABLED",
	},
}

// All returns every Feature switch, in the order the Features card lists
// them.
func All() []Switch {
	out := make([]Switch, count)
	for id, s := range switches {
		s.ID = ID(id)
		out[id] = s
	}
	return out
}

// Get returns the switch id names.
func Get(id ID) Switch {
	s := switches[id]
	s.ID = id
	return s
}

// ByKey returns the switch with key, reporting false if there is none.
func ByKey(key string) (Switch, bool) {
	for _, s := range All() {
		if s.Key == key {
			return s, true
		}
	}
	return Switch{}, false
}

// ForcedNote says which variable forces the switch.
func (s Switch) ForcedNote() string {
	return "Set by " + s.Env + " on this Host."
}

// Force is what the environment says about a switch.
type Force uint8

// The ways a switch can be forced.
const (
	// Unforced leaves the switch to the web UI.
	Unforced Force = iota
	ForcedOn
	ForcedOff
)

func (f Force) String() string {
	switch f {
	case ForcedOn:
		return "forced on"
	case ForcedOff:
		return "forced off"
	default:
		return "unforced"
	}
}

// Overrides holds what the environment forces, per switch.
type Overrides [count]Force

// Reason is the answer to a request for the feature id while it is off:
// forced off, it names the variable, as no one can turn it back on in the
// web UI.
func (o Overrides) Reason(id ID) string {
	s := Get(id)
	if o[id] == ForcedOff {
		return s.Env + " turns off " + s.Name + " on this Host."
	}
	return "An Owner turned off " + s.Name + " in Host settings."
}

// LogForced logs one line for each switch forced, such as "feature
// password reset forced off by ACOUSTIC_BOT_PASSWORD_RESET_ENABLED".
func LogForced(log *slog.Logger, forced Overrides) {
	for _, s := range All() {
		if f := forced[s.ID]; f != Unforced {
			log.Info(fmt.Sprintf("feature %s %s by %s", strings.ReplaceAll(s.Key, "-", " "), f, s.Env))
		}
	}
}

// ParseForce reads the value of a switch's variable: "true" or "false",
// in any case, force it; "" leaves it unforced; anything else is an error
// naming the variable.
func ParseForce(env, v string) (Force, error) {
	switch {
	case v == "":
		return Unforced, nil
	case strings.EqualFold(v, "true"):
		return ForcedOn, nil
	case strings.EqualFold(v, "false"):
		return ForcedOff, nil
	}
	return Unforced, fmt.Errorf("%s must be true or false, got %q", env, v)
}
