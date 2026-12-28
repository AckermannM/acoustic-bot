// Package voice is the voice-platform seam: what an Instance needs from a
// Voice platform, whatever that platform is. Each platform has an
// adapter that implements Platform, such as TeamSpeak 3's (internal/ts3);
// the Host holds one per Voice platform (Platforms) and picks it by the
// Instance's (PRD 3.6, ADR-0001, ADR-0006).
package voice

import (
	"context"
	"errors"
)

// Platform connects Instances to the Voice servers of one Voice platform.
type Platform interface {
	// Connect connects to a Voice server and returns once the server view
	// is ready, with the Session in the channel cfg names if the server has
	// it. It
	// doesn't retry: a failed attempt returns its cause.
	Connect(ctx context.Context, cfg Config) (Session, error)
}

// Identity is an Instance's identity on a Voice platform.
type Identity struct {
	// Secret is the exported identity, private key included, or a bot
	// account's token. It is a secret: it never leaves the Host.
	Secret string
	// Public is what the Voice server shows of it, such as a TeamSpeak UID
	// or a bot account's user ID.
	Public string
}

// IdentityGenerator is the part of an adapter whose platform lets anyone make
// an identity, unlike one with Properties.BotAccounts.
type IdentityGenerator interface {
	// NewIdentity generates a fresh identity for a new Instance.
	NewIdentity(ctx context.Context) (Identity, error)
}

// AccountChecker is the part of an adapter whose platform has
// Properties.BotAccounts: it looks at a bot account before an Instance uses
// it.
type AccountChecker interface {
	// CheckAccount signs in to the installation at address with a bot
	// account's token and returns what the account can reach. It fails with
	// ErrNoInstallation or ErrBadToken when that is what is wrong.
	CheckAccount(ctx context.Context, address, token string) (Account, error)
}

// Account is a bot account on an installation of a Voice platform.
type Account struct {
	// Address is the installation's, normalised.
	Address  string
	Identity Identity
	// Name is what the account is called.
	Name string
	// Communities are those the account is in.
	Communities []Community
	// InviteLink is where someone adds the account to a community. It is
	// set only while the account is in none.
	InviteLink string
}

// Community is a Voice server that shares its address with others: a Fluxer
// community.
type Community struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Channels are its voice channels, in the order it shows them.
	Channels []Channel `json:"channels"`
}

// Config is what a Session connects with.
type Config struct {
	// Platform is the Instance's Voice platform. The Host picks the adapter
	// by it.
	Platform PlatformID
	// Identity is Identity.Secret.
	Identity string
	Address  string
	// Community is the ID of the community at Address to connect to, on a
	// platform that has them.
	Community      string
	ServerPassword string
	Nickname       string
	// Channel is the path of the channel to join, its parents first,
	// separated by "/". Empty means the server's default channel.
	Channel string
	// ChannelID names the channel to join by its ID instead; set, it wins
	// over Channel.
	ChannelID       string
	ChannelPassword string
}

// Channel is a channel on a Voice server.
type Channel struct {
	ID       string `json:"id"`
	ParentID string `json:"parentId,omitempty"`
	Name     string `json:"name"`
	// Path is the channel's name after its parents' names, separated by "/".
	Path string `json:"path"`
	// Bitrate is the bitrate its audio is meant to have, in bit/s; 0 on a
	// platform whose channels don't say.
	Bitrate int `json:"-"`
	// Unavailable says why the Instance can't join the channel, "" if
	// nothing is known to stop it. A password doesn't count.
	Unavailable string `json:"unavailable,omitempty"`
	// Silenced says why nobody would hear the Instance in the channel, ""
	// if nothing is known to stop them.
	Silenced string `json:"silenced,omitempty"`
}

// Session is one connection to a Voice server.
type Session interface {
	// Channel returns the channel the Session is in.
	Channel() Channel
	// Channels returns the server's channels in the order it shows them.
	Channels() []Channel
	// Move moves the Session to the channel with that ID.
	Move(ctx context.Context, channelID, password string) error
	// Done is closed when the Session has ended.
	Done() <-chan struct{}
	// Err says why the Session ended: nil after Disconnect.
	Err() error
	// Disconnect leaves the server cleanly, so no ghost session is left.
	Disconnect(ctx context.Context) error
	// SendOpus sends one 20 ms frame of stereo Opus music to the channel;
	// an empty frame marks the end of the audio for now. A frame is at most
	// the platform's Properties.MaxOpusFrame bytes. It fails while the
	// Session isn't connected.
	SendOpus(frame []byte) error
	// Messages delivers the chat messages sent to the Session privately or
	// in its channel, not its own. It is closed when the Session ends.
	Messages() <-chan Message
	// Reply answers m where it was sent: privately to its sender, or in
	// the channel.
	Reply(ctx context.Context, m Message, text string) error
	// SendChannelMessage says text in the Session's channel.
	SendChannelMessage(ctx context.Context, text string) error
	// SetDescription shows text beside the Session on the Voice server, as
	// its description or whatever the platform has instead, such as Fluxer's
	// custom status; "" clears it.
	SetDescription(ctx context.Context, text string) error
	// Clients returns the other clients on the Voice server, in every
	// channel: people and bots, not the Session itself and not server
	// queries.
	Clients() []Client
	// Changes has a value after something an Instance reacts to changed:
	// the Session's own channel, its bitrate or whether the Session is heard
	// there, a Renamer's NicknameProblem, which channel a client is in, a client joining or leaving, or
	// who talks. Changes that come while nobody reads collapse into one. It
	// is closed when the Session ends.
	Changes() <-chan struct{}
}

// Renamer is the part of a Session on a platform where the nickname is set
// after connecting, and can change without connecting again. On others a
// nickname is used from the next connect on.
type Renamer interface {
	// SetNickname gives the Session another nickname, soon.
	SetNickname(nickname string)
	// NicknameProblem says why the Session goes by another name than the
	// nickname it was given, "" if nothing is known to be wrong. A change of
	// it is signalled on Changes.
	NicknameProblem() string
}

// Client is someone else connected to the Voice server.
type Client struct {
	// ID names the client's connection, for this session only, as
	// Speaker.ID does.
	ID string
	// UID is the client's Voice identity, such as a TeamSpeak UID.
	UID       string
	Nickname  string
	ChannelID string
	// Talking is whether the client talks in its channel right now;
	// whispers don't count.
	Talking bool
	// Bot is set for a client known to be a bot, such as another Instance:
	// it keeps no Instance company, and what it plays isn't talk. TeamSpeak
	// doesn't tell bots from people, so it is never set there.
	Bot bool
}

// Message is a chat message a Session received.
type Message struct {
	Text string
	From Speaker
	// Private is set for a message sent to the Session alone, unset for
	// one sent to its channel.
	Private bool
	// ChannelID is the chat the message was sent in, for Reply, on a
	// platform where the Session's channel may be another one by then or
	// private messages have a channel too, such as Fluxer. It is "" on
	// others, and for a private message the Session begins itself.
	ChannelID string
}

// Speaker is who sent a Message.
type Speaker struct {
	// ID names the sender's connection, for this session only.
	ID string
	// UID is the sender's Voice identity, such as a TeamSpeak UID.
	UID      string
	Nickname string
	// ServerGroups are the sender's server groups on the Voice server.
	ServerGroups []int64
}

// Errors an adapter wraps its failures in, so that the Instance can decide
// whether to try again without knowing the platform.
var (
	// ErrBanned is a ban. It is never retried.
	ErrBanned = errors.New("banned from the Voice server")
	// ErrKicked is a kick from the server, someone removing the Instance on
	// purpose.
	ErrKicked = errors.New("kicked from the Voice server")
	// ErrRefused is a refusal that trying again won't fix, such as a wrong
	// password or an address that can't be one.
	ErrRefused = errors.New("refused by the Voice server")
)

// ErrNoNewIdentity says that a platform's identities can't be generated: its
// adapter is no IdentityGenerator.
var ErrNoNewIdentity = errors.New("identities can't be generated on this Voice platform")

var (
	// ErrNoInstallation is returned by CheckAccount for an address without
	// an installation of the platform, or one that can't be reached.
	ErrNoInstallation = errors.New("no installation of this Voice platform at that address")
	// ErrBadToken is returned by CheckAccount for a token the installation
	// doesn't accept.
	ErrBadToken = errors.New("the Voice platform doesn't accept this token")
)

// Permanent reports whether err is a failure that trying again won't fix.
// Everything else, such as a timeout or a session the server hasn't reaped
// yet, is worth another attempt after a pause.
func Permanent(err error) bool {
	return errors.Is(err, ErrBanned) || errors.Is(err, ErrKicked) || errors.Is(err, ErrRefused)
}
