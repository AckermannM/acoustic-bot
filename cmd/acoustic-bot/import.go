package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/blob"
	"github.com/AckermannM/acoustic-bot/internal/config"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

const importUsage = `usage: acoustic-bot import sinusbot --data <copy of data/> --config <config.ini>
                                  [--external <path>] [--check | --dry-run]
                                  [--owner <username>]

  --data     a copy of SinusBot's data directory (sqlite3 .backup is safe
             while SinusBot runs); it is never written to
  --config   SinusBot's config.ini
  --external a copy of SinusBot's external music folder (ExternalFileBase);
             its files are copied in as Tracks. Without it they are skipped
  --check    read-only: print the backend, user_version, tables and row
             counts, and flag drift from the observed v8 schema
  --dry-run  report what an import would do without changing anything
  --owner    the Owner who runs the import and owns what it adds; needed
             only when the Host has several Owners

Importing writes into the Host's data directory (ACOUSTIC_BOT_DATA_DIR) and
saves a Markdown and a JSON report in its import-reports folder. Re-running
it adds what is new and updates what nobody edited here since.
`

// errDrift makes --check exit non-zero when it found drift.
var errDrift = errors.New("drift from the observed SinusBot schema; see above")

// usageError is a mistake in the command line; main prints the usage
// after it.
type usageError struct{ error }

func (e usageError) Unwrap() error { return e.error }

// importEnv is what an import needs from its surroundings.
type importEnv struct {
	// lookup reads the Host's configuration; os.LookupEnv in production.
	lookup func(string) (string, bool)
	// probe reads a blob's tags; audio.Probe in production.
	probe func(ctx context.Context, path string) (audio.Info, error)
}

// runImport runs "acoustic-bot import <args>".
func runImport(ctx context.Context, env importEnv, args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] != "sinusbot" {
		return usageError{errors.New("import: the only source is sinusbot")}
	}
	fs := flag.NewFlagSet("import sinusbot", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	check := fs.Bool("check", false, "")
	dryRun := fs.Bool("dry-run", false, "")
	data := fs.String("data", "", "")
	configPath := fs.String("config", "", "")
	owner := fs.String("owner", "", "")
	external := fs.String("external", "", "")
	if err := fs.Parse(args[1:]); err != nil {
		return usageError{fmt.Errorf("import sinusbot: %w", err)}
	}
	if *data == "" || *configPath == "" {
		return usageError{errors.New("import sinusbot: --data and --config are required")}
	}
	if *check {
		return checkSinusBot(ctx, *data, *configPath, stdout)
	}

	cfg, err := config.Load(env.lookup)
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer db.Close()
	who, err := importingOwner(ctx, db, *owner)
	if err != nil {
		return err
	}
	// Its own staging directory: opening a blob store clears the staging
	// directory, which a running Host may be using.
	blobs, err := blob.Open(filepath.Join(cfg.DataDir, "blobs"), filepath.Join(cfg.DataDir, "staging-import"))
	if err != nil {
		return err
	}
	report, err := sinusbot.Import(ctx, sinusbot.ImportOptions{
		DataDir:    *data,
		ConfigPath: *configPath,
		External:   *external,
		Store:      db,
		Blobs:      blobs,
		Owner:      who,
		Probe:      env.probe,
		DryRun:     *dryRun,
	})
	if err != nil {
		return err
	}
	md, js, err := report.Save(filepath.Join(cfg.DataDir, sinusbot.ReportsDir))
	if err != nil {
		return fmt.Errorf("save the report: %w", err)
	}
	if err := report.WriteSummary(stdout); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "\nReport: %s\n        %s\n", md, js)
	return err
}

func checkSinusBot(ctx context.Context, data, configPath string, stdout io.Writer) error {
	report, err := sinusbot.Check(ctx, data, configPath)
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

// importingOwner returns the Owner named username, or the Host's only
// Owner for "".
func importingOwner(ctx context.Context, db *store.Store, username string) (store.User, error) {
	if username != "" {
		u, err := db.UserByUsername(ctx, username)
		if errors.Is(err, store.ErrNotFound) || err == nil && !u.Owner {
			return store.User{}, fmt.Errorf("import sinusbot: %s isn't an Owner on this Host", username)
		}
		return u, err
	}
	users, err := db.Users(ctx)
	if err != nil {
		return store.User{}, err
	}
	var owners []store.User
	var names []string
	for _, u := range users {
		if u.Owner {
			owners = append(owners, u)
			names = append(names, u.Username)
		}
	}
	switch len(owners) {
	case 0:
		return store.User{}, errors.New("import sinusbot: the Host has no Owner yet; set it up in the web UI first, as imported items belong to the Owner who imports them")
	case 1:
		return owners[0], nil
	}
	return store.User{}, usageError{fmt.Errorf("import sinusbot: the Host has several Owners (%s); name the one importing with --owner", strings.Join(names, ", "))}
}

// productionImportEnv is the import's real surroundings.
var productionImportEnv = importEnv{lookup: os.LookupEnv, probe: audio.Probe}
