package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/AckermannM/acoustic-bot/internal/sinusbot"
)

const importUsage = `usage: acoustic-bot import sinusbot --check --data <copy of data/> --config <config.ini>

  --check   read-only: print the backend, user_version, tables and row
            counts, and flag drift from the observed v8 schema
  --data    a copy of SinusBot's data directory (sqlite3 .backup is safe
            while SinusBot runs); it is never written to
  --config  SinusBot's config.ini
`

// errDrift makes --check exit non-zero when it found drift.
var errDrift = errors.New("drift from the observed SinusBot schema; see above")

// usageError is a mistake in the command line; main prints the usage
// after it.
type usageError struct{ error }

func (e usageError) Unwrap() error { return e.error }

// runImport runs "acoustic-bot import <args>".
func runImport(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] != "sinusbot" {
		return usageError{errors.New("import: the only source is sinusbot")}
	}
	fs := flag.NewFlagSet("import sinusbot", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	check := fs.Bool("check", false, "")
	data := fs.String("data", "", "")
	config := fs.String("config", "", "")
	if err := fs.Parse(args[1:]); err != nil {
		return usageError{fmt.Errorf("import sinusbot: %w", err)}
	}
	if *data == "" || *config == "" {
		return usageError{errors.New("import sinusbot: --data and --config are required")}
	}
	if !*check {
		return errors.New("import sinusbot: importing isn't built yet; run it with --check")
	}
	report, err := sinusbot.Check(ctx, *data, *config)
	if err != nil {
		return err
	}
	if err := report.WriteText(stdout); err != nil {
		return err
	}
	if len(report.Drift) > 0 {
		return errDrift
	}
	return nil
}
