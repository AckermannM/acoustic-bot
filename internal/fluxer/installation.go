package fluxer

import (
	"context"
	"fmt"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/invaliduser231/fluxer-go"
)

// discover reads the discovery document of the installation at address,
// which says where its API and gateway are. Every client and gateway session
// is made from the result: fluxer-go's defaults are the public fluxer.app,
// which must never see the token.
func discover(ctx context.Context, address string) (*fluxer.Instance, error) {
	origin, err := fluxer.NormalizeOrigin(voice.Fluxer.NormaliseAddress(address))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", voice.ErrRefused, explainDiscovery(err))
	}
	in, err := fluxer.Discover(ctx, origin)
	if err != nil {
		return nil, fmt.Errorf("find the Fluxer installation: %w", explainDiscovery(err))
	}
	return in, nil
}
