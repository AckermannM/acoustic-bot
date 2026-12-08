package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/config"
	"github.com/AckermannM/acoustic-bot/internal/export"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

const exportUsage = `usage: acoustic-bot export --out <folder>

  --out  the folder to write; it must not exist yet or be empty

Writes everything on the Host into the folder: the Library's audio as
"library/<folders>/Artist - Title.ext", the Sounds in "sounds/", a JSON
manifest (manifest.json) and a dump of the database (acoustic-bot.db),
all readable without acoustic-bot. The dump holds no passwords, tokens,
Egress credentials or Instance identities, and YouTube cookies are never
exported. It can run while the Host runs.
`

// runExport runs "acoustic-bot export <args>". lookup reads the Host's
// configuration; os.LookupEnv in production.
func runExport(ctx context.Context, lookup func(string) (string, bool), args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	out := fs.String("out", "", "")
	if err := fs.Parse(args); err != nil {
		return usageError{fmt.Errorf("export: %w", err)}
	}
	if *out == "" || fs.NArg() > 0 {
		return usageError{errors.New("export: --out is required, and nothing else")}
	}
	cfg, err := config.Load(lookup)
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer db.Close()
	sum, err := export.Write(ctx, export.Options{
		Store:   db,
		BlobDir: filepath.Join(cfg.DataDir, "blobs"),
		Out:     *out,
		Version: version,
		Now:     time.Now(),
	})
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "Exported %d Track(s), %d Sound(s), %d Station(s) and %d Playlist(s) to %s\n",
		sum.Tracks, sum.Sounds, sum.Stations, sum.Playlists, *out); err != nil {
		return err
	}
	for _, m := range sum.Missing {
		if _, err := fmt.Fprintf(stdout, "Missing from the blob store, listed without a file: %s\n", m); err != nil {
			return err
		}
	}
	return nil
}
