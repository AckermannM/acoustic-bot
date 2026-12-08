// Command acoustic-bot-egress is a residential Egress: it pairs with an
// acoustic-bot Host, keeps one tunnel open to it over the Host's HTTPS
// address, and carries the Host's yt-dlp traffic out through this
// network's IP address. It needs no open port: it only dials out.
//
// Private, LAN and link-local destinations are always refused, and only
// allowlisted domains are reached; both are decided here, not by the Host.
// See docs/egress.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/AckermannM/acoustic-bot/internal/egress/agent"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: acoustic-bot-egress [command]

commands:
  run      pair if needed, then carry the Host's traffic (default)
  version  print the version

environment:
  ACOUSTIC_URL               the Host's address, e.g. https://music.example.org
  ACOUSTIC_PAIRING_TOKEN     the token Add egress shows; needed once
  ACOUSTIC_EGRESS_DATA_DIR   where the credential is kept (default /data)
  ACOUSTIC_EGRESS_ALLOW      more allowed domains, comma-separated
  ACOUSTIC_EGRESS_ALLOW_ANY  true to allow every public destination
`

func main() {
	cmd := "run"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "run":
		err = run()
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "acoustic-bot-egress:", err)
		if errors.Is(err, agent.ErrRevoked) || errors.Is(err, agent.ErrPairingRefused) {
			// Retrying can't help; the systemd unit doesn't restart on it.
			os.Exit(exitNeedsPairing)
		}
		os.Exit(1)
	}
}

// exitNeedsPairing is the exit status when the Egress must be paired
// (again) with a new token.
const exitNeedsPairing = 3

func run() error {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(log)
	cfg, err := agent.ConfigFromEnv(os.LookupEnv)
	if err != nil {
		return err
	}
	cfg.Log = log
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("acoustic-bot-egress started", "version", version, "host", cfg.URL,
		"allow_any", cfg.Dialer.Allow.Any, "allow", cfg.Dialer.Allow.Domains)
	err = agent.Run(ctx, cfg)
	if errors.Is(err, agent.ErrRevoked) {
		log.Error("revoked by the Host: delete the credential in the data directory and pair again with a new token")
	}
	return err
}
