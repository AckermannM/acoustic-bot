package fluxer

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/invaliduser231/fluxer-go"
)

var (
	errTokenRejected = fmt.Errorf("%w: Fluxer doesn't accept the bot token", voice.ErrRefused)
	errNotAMember    = fmt.Errorf("%w: the bot account isn't in the community", voice.ErrRefused)
	errNoSuchChannel = fmt.Errorf("%w: the community has no such voice channel", voice.ErrRefused)
	errKicked        = fmt.Errorf("%w: a moderator disconnected the bot account from voice", voice.ErrKicked)
	// errLeftVoice ends a Session whose bot account is out of voice though
	// nobody wanted that.
	errLeftVoice = say("the bot account lost its voice connection")
	// errNewGatewaySession ends a Session that is older than its gateway
	// session, as after a restart of the installation.
	errNewGatewaySession = say("the installation has forgotten the bot account's connection, perhaps in a restart")
)

// classifyAPI wraps an error of the API, asked for the community, in the
// voice error that says whether it is worth another attempt.
func classifyAPI(err error) error {
	if errors.Is(err, fluxer.ErrTokenRejected) {
		return errTokenRejected
	}
	if banned, ok := errors.AsType[*fluxer.BanError](err); ok {
		return fmt.Errorf("%w: %w", voice.ErrBanned, banned)
	}
	if refused, ok := errors.AsType[*fluxer.APIError](err); ok &&
		(refused.Status == http.StatusForbidden || refused.Status == http.StatusNotFound) && fromFluxer(refused) {
		return errNotAMember
	}
	return explain(err)
}

// classifyGateway does so for the error a gateway session ended with. It only
// ends by itself when connecting again won't help.
func classifyGateway(err error) error {
	if errors.Is(err, fluxer.ErrInvalidToken) {
		return errTokenRejected
	}
	if banned, ok := errors.AsType[*fluxer.BanError](err); ok {
		return fmt.Errorf("%w: %w", voice.ErrBanned, banned)
	}
	if closed, ok := errors.AsType[*fluxer.CloseError](err); ok {
		return refusedFor(fmt.Sprintf("the installation closed the connection with code %d", closed.Code))
	}
	return fmt.Errorf("%w: %w", voice.ErrRefused, explain(err))
}

// fromFluxer reports whether Fluxer itself gave the answer, not a proxy in
// front of an installation that is down: Fluxer's answers carry a code of
// their own, and fluxer-go fills in these for others.
func fromFluxer(e *fluxer.APIError) bool { return e.Code != "FORBIDDEN" && e.Code != "NOT_FOUND" }

// refusals say what the codes of refused voice commands mean, and which of
// them trying again won't fix. Fluxer's source lists them; its documentation
// has only some. What Fluxer calls a voice server is a media server here, as a
// Voice server is the community.
var refusals = map[string]struct {
	permanent bool
	reason    string
}{
	"VOICE_PERMISSION_DENIED":             {true, reasonMayNotJoin},
	"VOICE_CHANNEL_FULL":                  {false, "the voice channel is full"},
	"VOICE_MEMBER_TIMED_OUT":              {false, "the bot account is timed out in the community"},
	"VOICE_CONNECTION_LIMIT_REACHED":      {false, "the bot account has too many voice connections"},
	"VOICE_UPDATE_RATE_LIMITED":           {false, "too many attempts to join a voice channel in a short time"},
	"VOICE_TOKEN_FAILED":                  {false, "the installation's media server isn't available"},
	"VOICE_ENGINE_UNAVAILABLE":            {false, "the installation's media server isn't available"},
	"VOICE_NOT_CONFIGURED":                {true, "the installation has no media server"},
	"VOICE_CHANNEL_NOT_FOUND":             {true, "the community has no such voice channel"},
	"VOICE_AGE_RESTRICTED":                {true, "the voice channel is age-restricted, and the bot account isn't allowed in"},
	"VOICE_ACCOUNT_VERIFICATION_REQUIRED": {true, "the bot account must be verified first"},
	"VOICE_UNCLAIMED_ACCOUNT":             {true, "the bot account must be claimed first"},
	fluxer.VoiceP2PConsentRequired:        {true, reasonPeerToPeer},
	fluxer.VoiceP2PUnavailable:            {true, reasonPeerToPeer},
	// What a bot gets from Fluxer's own media server, the successor of
	// LiveKit (ADR 0006).
	"VOICE_E2EE_REQUIRED": {true, "the installation uses Fluxer's new media server, which doesn't let bots in"},
}

// Why a bot can't join a channel, also shown in the channel list.
const (
	reasonPeerToPeer = "bots can't take part in peer-to-peer calls"
	reasonMayNotJoin = "the bot account isn't allowed to join it"
	reasonMayNotTalk = "the bot account isn't allowed to speak there"
)

// reasonMayNotRename is why the bot has another name than its nickname.
const reasonMayNotRename = "the bot account isn't allowed to change its nickname in the community"

// classifyVoice does so for a voice command the gateway refused.
func classifyVoice(e *fluxer.GatewayError) error {
	r, known := refusals[e.Code]
	switch {
	case !known:
		return say("the Voice server refused the voice channel: " + cmp.Or(codeOf(e.Code), "no reason given"))
	case r.permanent:
		return refusedFor(r.reason)
	}
	return say(r.reason)
}

// refusedFor is a refusal for good, for that reason.
func refusedFor(reason string) error { return fmt.Errorf("%w: %s", voice.ErrRefused, reason) }
