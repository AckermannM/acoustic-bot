// Package sinusbot reads a copy of a SinusBot data directory, for the
// importer. It only ever reads: databases are opened read-only and
// immutable, so not even a lock or journal file is created next to them.
//
// What it expects is documented in docs/sinusbot-library-format.md.
package sinusbot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// globalDB is the database of bot-level limits next to the bot databases.
const globalDB = "global.sqlite"

// Source is an opened SinusBot data directory with one bot.
type Source struct {
	// DataDir is the data directory.
	DataDir string
	// BotID is the bot's id, which names its database and blob folder.
	BotID string
	// BotDB is the path of the bot's database.
	BotDB string

	db     *sql.DB
	global *sql.DB
}

// Open opens the data directory dataDir read-only. It must hold exactly
// one bot database, db/<botId>.sqlite.
func Open(dataDir string) (*Source, error) {
	dbDir := filepath.Join(dataDir, "db")
	matches, err := filepath.Glob(filepath.Join(dbDir, "*.sqlite"))
	if err != nil {
		return nil, err
	}
	var bots []string
	for _, m := range matches {
		if filepath.Base(m) != globalDB {
			bots = append(bots, m)
		}
	}
	switch len(bots) {
	case 0:
		if _, err := os.Stat(dbDir); err != nil {
			return nil, fmt.Errorf("no SinusBot database: %w (is %s a SinusBot data directory?)", err, dataDir)
		}
		return nil, fmt.Errorf("no SinusBot bot database in %s: SinusBot may be using a MySQL backend, and the importer reads SQLite only", dbDir)
	case 1:
	default:
		names := make([]string, len(bots))
		for i, b := range bots {
			names[i] = filepath.Base(b)
		}
		return nil, fmt.Errorf("%d bot databases in %s (%s): the importer handles an install with one bot", len(bots), dbDir, strings.Join(names, ", "))
	}
	s := &Source{
		DataDir: dataDir,
		BotID:   strings.TrimSuffix(filepath.Base(bots[0]), ".sqlite"),
		BotDB:   bots[0],
	}
	if s.db, err = openReadOnly(s.BotDB); err != nil {
		return nil, err
	}
	if g := filepath.Join(dbDir, globalDB); fileExists(g) {
		if s.global, err = openReadOnly(g); err != nil {
			s.db.Close()
			return nil, err
		}
	}
	return s, nil
}

// Close closes the databases.
func (s *Source) Close() error {
	var err error
	if s.global != nil {
		err = s.global.Close()
	}
	return errors.Join(s.db.Close(), err)
}

// openReadOnly opens the SQLite database at path so that nothing is ever
// written: immutable also skips locking, which would create no file in a
// rollback-journal database but is not needed on a copy either.
func openReadOnly(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := (&url.URL{
		Scheme:   "file",
		Path:     abs,
		RawQuery: "mode=ro&immutable=1",
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	return db, nil
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// column is one column as PRAGMA table_info reports it.
type column struct {
	name, typ string
}

// schema returns the tables of db and their columns, in table order.
func schema(ctx context.Context, db *sql.DB) (map[string][]column, []string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY rowid`)
	if err != nil {
		return nil, nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, nil, err
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	tables := map[string][]column{}
	for _, n := range names {
		cols, err := db.QueryContext(ctx, `SELECT name, type FROM pragma_table_info(?)`, n)
		if err != nil {
			return nil, nil, err
		}
		for cols.Next() {
			var c column
			if err := cols.Scan(&c.name, &c.typ); err != nil {
				cols.Close()
				return nil, nil, err
			}
			tables[n] = append(tables[n], c)
		}
		cols.Close()
		if err := cols.Err(); err != nil {
			return nil, nil, err
		}
	}
	return tables, names, nil
}

// countRows counts the rows of table, which must be a name read from the
// database itself.
func countRows(ctx context.Context, db *sql.DB, table string) (int, error) {
	var n int
	q := `SELECT count(*) FROM "` + strings.ReplaceAll(table, `"`, `""`) + `"`
	err := db.QueryRowContext(ctx, q).Scan(&n)
	return n, err
}

// sortedKeys returns m's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
