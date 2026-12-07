package migrate_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/AckermannM/acoustic-bot/internal/store/migrate"
	_ "modernc.org/sqlite"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func version(t *testing.T, db *sql.DB) int {
	t.Helper()
	v, err := migrate.Version(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func tables(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT name FROM sqlite_schema WHERE type = 'table' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return names
}

func TestRunAppliesMigrationsInOrder(t *testing.T) {
	db := openDB(t)
	fsys := fstest.MapFS{
		// 0002 depends on 0001, so applying them out of order fails.
		"0002_add_b.sql": {Data: []byte(`ALTER TABLE a ADD COLUMN b TEXT;`)},
		"0001_a.sql":     {Data: []byte(`CREATE TABLE a (id INTEGER PRIMARY KEY);`)},
	}
	if err := migrate.Run(context.Background(), db, fsys); err != nil {
		t.Fatal(err)
	}
	if v := version(t, db); v != 2 {
		t.Errorf("version = %d, want 2", v)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO a (b) VALUES ('x')`); err != nil {
		t.Errorf("schema not migrated: %v", err)
	}
}

func TestRunIsIdempotent(t *testing.T) {
	db := openDB(t)
	fsys := fstest.MapFS{"0001_a.sql": {Data: []byte(`CREATE TABLE a (id INTEGER PRIMARY KEY);`)}}
	for range 2 {
		if err := migrate.Run(context.Background(), db, fsys); err != nil {
			t.Fatal(err)
		}
	}
	if v := version(t, db); v != 1 {
		t.Errorf("version = %d, want 1", v)
	}
}

func TestRunAppliesOnlyNewMigrations(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	v1 := fstest.MapFS{"0001_a.sql": {Data: []byte(`CREATE TABLE a (id INTEGER PRIMARY KEY);`)}}
	if err := migrate.Run(ctx, db, v1); err != nil {
		t.Fatal(err)
	}
	v2 := fstest.MapFS{
		"0001_a.sql": v1["0001_a.sql"],
		"0002_b.sql": {Data: []byte(`CREATE TABLE b (id INTEGER PRIMARY KEY);`)},
	}
	if err := migrate.Run(ctx, db, v2); err != nil {
		t.Fatal(err)
	}
	if got := tables(t, db); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("tables = %v, want [a b]", got)
	}
}

func TestRunRollsBackAFailedMigration(t *testing.T) {
	db := openDB(t)
	fsys := fstest.MapFS{
		"0001_a.sql": {Data: []byte(`CREATE TABLE a (id INTEGER PRIMARY KEY);`)},
		"0002_bad.sql": {Data: []byte(`CREATE TABLE b (id INTEGER PRIMARY KEY);
			INSERT INTO no_such_table VALUES (1);`)},
	}
	if err := migrate.Run(context.Background(), db, fsys); err == nil {
		t.Fatal("expected an error")
	}
	if v := version(t, db); v != 1 {
		t.Errorf("version = %d, want 1", v)
	}
	if got := tables(t, db); len(got) != 1 || got[0] != "a" {
		t.Errorf("tables = %v, want [a]: the failed migration left a partial schema", got)
	}
}

func TestRunRejects(t *testing.T) {
	stmt := []byte(`SELECT 1;`)
	cases := map[string]fstest.MapFS{
		"gap in numbering":   {"0001_a.sql": {Data: stmt}, "0003_c.sql": {Data: stmt}},
		"duplicate number":   {"0001_a.sql": {Data: stmt}, "0001_b.sql": {Data: stmt}},
		"unnumbered file":    {"init.sql": {Data: stmt}},
		"numbering from two": {"0002_b.sql": {Data: stmt}},
	}
	for name, fsys := range cases {
		t.Run(name, func(t *testing.T) {
			db := openDB(t)
			if err := migrate.Run(context.Background(), db, fsys); err == nil {
				t.Error("expected an error")
			}
			if v := version(t, db); v != 0 {
				t.Errorf("version = %d, want 0: nothing should run", v)
			}
		})
	}
}

func TestRunRefusesADatabaseFromANewerVersion(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	newer := fstest.MapFS{
		"0001_a.sql": {Data: []byte(`CREATE TABLE a (id INTEGER PRIMARY KEY);`)},
		"0002_b.sql": {Data: []byte(`CREATE TABLE b (id INTEGER PRIMARY KEY);`)},
	}
	if err := migrate.Run(ctx, db, newer); err != nil {
		t.Fatal(err)
	}
	older := fstest.MapFS{"0001_a.sql": newer["0001_a.sql"]}
	if err := migrate.Run(ctx, db, older); err == nil {
		t.Error("expected an error: the database was migrated by a newer acoustic-bot")
	}
}
