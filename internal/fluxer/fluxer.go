// Package fluxer is the Fluxer adapter behind the voice seam. It is the only
// package that imports fluxer-go, its voice module and LiveKit's SDK
// (ADR-0006), each pinned to an exact version in go.mod: fluxer-go is young
// and Fluxer will replace LiveKit.
//
// A Session is one gateway connection of a bot account that sits in a voice
// channel of one community. Each concern has a file of its own, with a part
// of the Session that listens to the events it needs:
//
//   - installation.go finds an installation's API and gateway
//   - account.go checks a bot account before an Instance uses it
//   - community.go knows the community's channels
//   - place.go joins, moves and leaves voice
//   - room.go joins the LiveKit room that carries a channel's audio, and
//     publishes the music there
//   - session.go starts and ends all of it
//   - audio.go hands the music to the room the bot is in
//   - chat.go reads and answers what people write, markup.go keeps the
//     answers plain
//   - nowplaying.go announces what plays and shows it as the custom status
//   - nickname.go sets the bot account's nickname in the community
//   - presence.go knows who is in which voice channel
//   - errors.go says which failures are worth another attempt, problems.go
//     puts them in words that repeat nothing a server sent
package fluxer

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// Platform is Fluxer.
type Platform struct {
	// Log receives the adapter's log; nil means slog.Default.
	Log *slog.Logger
	// JoinRoom joins the room of a voice channel; nil means LiveKit's SDK.
	JoinRoom JoinRoom
}

var (
	_ voice.Platform       = Platform{}
	_ voice.AccountChecker = Platform{}
)

// NewIdentity always fails: a bot account is made on Fluxer.
func (p Platform) NewIdentity(context.Context) (voice.Identity, error) {
	return voice.Identity{}, voice.ErrNoNewIdentity
}

// Connect signs in to the installation and joins the voice channel cfg names
// by ID. fluxer-go repairs a dropped gateway connection by itself; when the
// Session is over, the Instance decides whether to try again.
func (p Platform) Connect(ctx context.Context, cfg voice.Config) (voice.Session, error) {
	if cfg.ChannelID == "" {
		return nil, fmt.Errorf("%w: no voice channel is chosen", voice.ErrRefused)
	}
	in, err := discover(ctx, cfg.Address)
	if err != nil {
		return nil, err
	}
	client := in.NewClient(cfg.Identity)
	// Says so if the token is wrong or the account isn't in the community;
	// the gateway would only stay silent about the latter.
	if _, err := client.Guild(ctx, cfg.Community); err != nil {
		return nil, classifyAPI(err)
	}
	s := newSession(in, client, cfg, p.log(), p.joinRoom())
	if err := s.start(ctx, cfg.ChannelID); err != nil {
		s.close(err)
		return nil, err
	}
	return s, nil
}

func (p Platform) joinRoom() JoinRoom {
	if p.JoinRoom != nil {
		return p.JoinRoom
	}
	return joinLiveKit(p.log())
}

func (p Platform) log() *slog.Logger {
	return slog.New(shortErrors{cmp.Or(p.Log, slog.Default()).Handler()})
}

// errNotConnected fails what needs a Session that hasn't ended.
var errNotConnected = say("not connected to Fluxer")
