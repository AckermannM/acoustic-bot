package fluxer

import (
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
	// errLeftVoice ends a Session whose bot account left voice without being
	// asked to.
	errLeftVoice = errors.New("the bot account is no longer in voice")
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
		(refused.Status == http.StatusForbidden || refused.Status == http.StatusNotFound) {
		return errNotAMember
	}
	return err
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
	return fmt.Errorf("%w: %w", voice.ErrRefused, err)
}

// classifyVoice does so for a voice command the gateway refused.
func classifyVoice(e *fluxer.GatewayError) error {
	return fmt.Errorf("the Voice server refused the voice channel: %s", e.Code)
}
