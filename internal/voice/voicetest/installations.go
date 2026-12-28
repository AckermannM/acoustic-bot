package voicetest

import (
	"context"
	"fmt"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// Installations is a fake voice.Platform with several installations, each
// with people of its own, by their normalised address.
type Installations map[string]*Platform

// Connect connects to the installation at cfg.Address.
func (in Installations) Connect(ctx context.Context, cfg voice.Config) (voice.Session, error) {
	p, ok := in[cfg.Platform.NormaliseAddress(cfg.Address)]
	if !ok {
		return nil, fmt.Errorf("%w: no installation at %q", voice.ErrRefused, cfg.Address)
	}
	return p.Connect(ctx, cfg)
}
