// Package migrate brings an SQLite database's schema up to date.
//
// Migrations are files named NNNN_description.sql, numbered from 0001
// without gaps. The schema version is SQLite's user_version: the number of
// the last migration applied. Each migration runs in its own transaction
// together with the version bump, so a failed migration leaves the database
// at the previous version.
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strconv"
)

var fileNamePattern = regexp.MustCompile(`^(\d{4})_[a-z0-9_]+\.sql$`)

type migration struct {
	version int
	file    string
}

// Version returns the database's schema version, 0 for a new database.
func Version(ctx context.Context, db *sql.DB) (int, error) {
	var v int
	err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v)
	return v, err
}

// Run applies the migrations in fsys's root directory that db hasn't seen
// yet. It refuses a database migrated by a newer release, since that
// release's schema is unknown to this one.
func Run(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	migrations, err := load(fsys)
	if err != nil {
		return err
	}
	current, err := Version(ctx, db)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if current > len(migrations) {
		return fmt.Errorf("database schema version %d is newer than this release knows (%d); refusing to start an older acoustic-bot on it", current, len(migrations))
	}
	for _, m := range migrations[current:] {
		if err := apply(ctx, db, fsys, m); err != nil {
			return err
		}
	}
	return nil
}

func load(fsys fs.FS) ([]migration, error) {
	files, err := fs.Glob(fsys, "*")
	if err != nil {
		return nil, err
	}
	var ms []migration
	for _, f := range files {
		m := fileNamePattern.FindStringSubmatch(path.Base(f))
		if m == nil {
			return nil, fmt.Errorf("migration %q: name must look like 0001_description.sql", f)
		}
		v, _ := strconv.Atoi(m[1])
		ms = append(ms, migration{version: v, file: f})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].version < ms[j].version })
	for i, m := range ms {
		if m.version != i+1 {
			return nil, fmt.Errorf("migration %q: expected number %04d; migrations must be numbered from 0001 without gaps or duplicates", m.file, i+1)
		}
	}
	return ms, nil
}

func apply(ctx context.Context, db *sql.DB, fsys fs.FS, m migration) error {
	body, err := fs.ReadFile(fsys, m.file)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	if _, err := tx.ExecContext(ctx, string(body)); err != nil {
		return fmt.Errorf("migration %s: %w", m.file, err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, m.version)); err != nil {
		return fmt.Errorf("migration %s: set version: %w", m.file, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("migration %s: commit: %w", m.file, err)
	}
	return nil
}
