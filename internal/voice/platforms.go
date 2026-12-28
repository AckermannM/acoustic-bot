package voice

import (
	"net"
	"regexp"
	"strings"
	"time"
)

// PlatformID names a Voice platform: each Instance is stored with its own,
// and the Host picks the adapter by it.
type PlatformID string

const (
	// TeamSpeak3 is TeamSpeak 3, the platform of an Instance created
	// without naming one.
	TeamSpeak3 PlatformID = "teamspeak3"
	// Fluxer is Fluxer.
	Fluxer PlatformID = "fluxer"
)

// Platforms are a Host's adapters: the Voice platforms its Instances can
// connect to.
type Platforms map[PlatformID]Platform

// Properties are what the code above the voice seam needs to know about a
// Voice platform without asking its adapter. The zero value is a platform
// without any of these limits and features.
type Properties struct {
	// Name is what people call the platform.
	Name string
	// Passwords is whether its Voice servers and channels can have
	// passwords.
	Passwords bool
	// BotAccounts is whether an Instance uses a bot account made on the
	// platform, with a token, and belongs to one community there. Its
	// adapter is an AccountChecker.
	BotAccounts bool
	// VoiceIdentities is whether Users can link their Voice identities on
	// the platform. Without it everyone there is a Guest, whatever their
	// UID.
	VoiceIdentities bool
	// Installations is whether the platform consists of installations that
	// each hand out UIDs of their own: the same UID on two of them is two
	// people. Without it a UID is the same person on every Voice server.
	Installations bool
	// NumericUIDs is whether every UID is a number.
	NumericUIDs bool
	// ServerGroups is whether its Voice servers have server groups, which
	// Grants can go to.
	ServerGroups bool
	// ExampleAddress is what the address of a Voice server may look like.
	ExampleAddress string
	// KeepsChat is whether the chat of a channel is kept, for whoever may
	// read it later.
	KeepsChat bool
	// MaxOpusFrame is the size in bytes of the largest Opus frame a Session
	// can send; 0 means any size.
	MaxOpusFrame int
	// ConnectSpacing is the least time between two attempts to connect to
	// one Voice server host, across all Instances; 0 means none.
	ConnectSpacing time.Duration

	// normaliseAddress returns a trimmed address, not empty, in the form in
	// which addresses compare equal; nil means in lower case.
	normaliseAddress func(string) string
	// plainLink takes the platform's chat markup off a link; nil means
	// there is none.
	plainLink func(string) string
}

var properties = map[PlatformID]Properties{
	TeamSpeak3: {
		Name:            "TeamSpeak 3",
		Passwords:       true,
		VoiceIdentities: true,
		ServerGroups:    true,
		ExampleAddress:  "ts.example.org",
		// TeamSpeak drops a larger voice frame without an error.
		MaxOpusFrame: 484,
		// TeamSpeak bans an IP that connects several times in quick
		// succession (error 3331, flood ban), so several Instances starting
		// together, or a User clicking connect and disconnect in a row,
		// take turns instead.
		ConnectSpacing: 5 * time.Second,

		normaliseAddress: teamSpeakAddress,
		plainLink:        plainTeamSpeakLink,
	},
	Fluxer: {
		Name:            "Fluxer",
		BotAccounts:     true,
		VoiceIdentities: true,
		Installations:   true,
		NumericUIDs:     true,
		ExampleAddress:  "fluxer.example.org",
		KeepsChat:       true,

		normaliseAddress: fluxerOrigin,
		plainLink:        plainFluxerLink,
	},
}

// Properties returns what is known about the platform: nothing for an
// unknown one.
func (p PlatformID) Properties() Properties { return properties[p] }

// NormaliseAddress returns a Voice server's address in the form in which
// addresses on the platform compare equal: host:port in lower case on
// TeamSpeak, the web address of the installation on Fluxer. It returns ""
// for an empty addr.
func (p PlatformID) NormaliseAddress(addr string) string {
	addr = strings.TrimSpace(addr)
	if normalise := p.Properties().normaliseAddress; addr != "" && normalise != nil {
		return normalise(addr)
	}
	return strings.ToLower(addr)
}

// teamSpeakPort is the port of a TeamSpeak address without one.
const teamSpeakPort = "9987"

func teamSpeakAddress(addr string) string {
	addr = strings.ToLower(addr)
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = strings.Trim(addr, "[]"), teamSpeakPort
	}
	return net.JoinHostPort(host, port)
}

// fluxerOrigin returns the origin of a Fluxer installation, such as
// https://fluxer.example.org: https unless addr says otherwise, and without
// the scheme's own port. What isn't an origin comes back in lower case.
func fluxerOrigin(addr string) string {
	addr = strings.ToLower(addr)
	if !strings.Contains(addr, "://") {
		addr = "https://" + addr
	}
	addr = strings.TrimRight(addr, "/")
	switch scheme, _, _ := strings.Cut(addr, "://"); scheme {
	case "https":
		return strings.TrimSuffix(addr, ":443")
	case "http":
		return strings.TrimSuffix(addr, ":80")
	}
	return addr
}

// PlainLink returns a link sent in chat on the platform without the
// platform's markup. Anything else comes back unchanged.
func (p PlatformID) PlainLink(text string) string {
	if plain := p.Properties().plainLink; plain != nil {
		return plain(text)
	}
	return text
}

// teamSpeakLink is how TeamSpeak marks links in chat: [URL]link[/URL], or
// [URL=link]text[/URL].
var teamSpeakLink = regexp.MustCompile(`(?i)^\[url(?:=([^\]]+))?\](.*)\[/url\]$`)

func plainTeamSpeakLink(text string) string {
	m := teamSpeakLink.FindStringSubmatch(text)
	switch {
	case m == nil:
		return text
	case m[1] != "":
		return strings.TrimSpace(m[1])
	}
	return strings.TrimSpace(m[2])
}

var (
	// fluxerMaskedLink is a link with a text of its own on Fluxer:
	// [text](link), where the link may be in angle brackets.
	fluxerMaskedLink = regexp.MustCompile(`^\[[^\]]*\]\(\s*(.*?)\s*\)$`)
	// fluxerAngleLink is a link without a preview on Fluxer: <link>.
	fluxerAngleLink = regexp.MustCompile(`^<([^<>\s]+)>$`)
)

func plainFluxerLink(text string) string {
	if m := fluxerMaskedLink.FindStringSubmatch(text); m != nil {
		text = m[1]
	}
	if m := fluxerAngleLink.FindStringSubmatch(text); m != nil {
		text = m[1]
	}
	return text
}
