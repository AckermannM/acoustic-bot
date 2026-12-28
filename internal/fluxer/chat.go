package fluxer

import (
	"context"
	"errors"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// errNoChat fails everything a Fluxer Instance would write: it has no chat
// yet.
var errNoChat = errors.New("chat isn't supported on Fluxer yet")

// Messages delivers nothing yet; it is closed when the Session ends.
func (s *session) Messages() <-chan voice.Message { return s.messages }

func (s *session) Reply(context.Context, voice.Message, string) error { return errNoChat }

func (s *session) SendChannelMessage(context.Context, string) error { return errNoChat }

func (s *session) SetDescription(context.Context, string) error { return errNoChat }
