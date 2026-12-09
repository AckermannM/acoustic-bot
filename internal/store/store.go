// Package store owns the Host's SQLite database on the data volume.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	"github.com/AckermannM/acoustic-bot/internal/store/migrate"
	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

//go:embed migrations/*.sql
var migrations embed.FS

// FileName is the database's file name inside the data directory.
const FileName = "acoustic-bot.db"

// Store is the Host's database.
type Store struct {
	db *sql.DB
	// index is the Library's search index, built when the store opens.
	index *searchIndex
	// watchers hear of every change to the Library and the Sounds.
	watchers changeWatchers
}

// Open opens the database in dataDir, creating the directory and the
// database if needed, and runs any pending migrations.
func Open(ctx context.Context, dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	// A file: URL always gets "//", so a relative path would read as a host
	// ("file://data/..."); SQLite needs it absolute.
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data directory: %w", err)
	}
	dsn := (&url.URL{
		Scheme: "file",
		Path:   filepath.Join(dataDir, FileName),
		RawQuery: url.Values{"_pragma": {
			"foreign_keys(1)",
			"journal_mode(WAL)",
			"busy_timeout(5000)",
			"synchronous(NORMAL)",
		}}.Encode(),
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate.Run(ctx, db, sub); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	s := &Store{db: db}
	if err := s.loadIndex(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("build the search index: %w", err)
	}
	return s, nil
}

// Ping checks that the database answers.
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// SchemaVersion returns the number of the last migration applied.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	return migrate.Version(ctx, s.db)
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}
