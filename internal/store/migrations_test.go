package store_test

import (
	"database/sql"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/store/migrate"
)

// migratedTo creates a database in dir migrated up to and including the
// migration numbered last, and returns it open.
func migratedTo(t *testing.T, dir string, last string) *sql.DB {
	t.Helper()
	all := os.DirFS("migrations")
	names, err := fs.Glob(all, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	older := fstest.MapFS{}
	for _, n := range names {
		if n[:4] > last {
			continue
		}
		b, err := fs.ReadFile(all, n)
		if err != nil {
			t.Fatal(err)
		}
		older[n] = &fstest.MapFile{Data: b}
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrate.Run(t.Context(), db, older); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestQueuePermissionsAreRemovedAndNeverBecomeControl(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db := migratedTo(t, dir, "0011")
	// Bouncers could queue without Control; DJs had both.
	for _, q := range []string{
		`INSERT INTO roles (name, created_at) VALUES ('Bouncers', 0), ('DJs', 0)`,
		`INSERT INTO role_permissions (role_id, permission)
		 SELECT r.id, p.value FROM roles r, json_each('["library.view", "queue.add", "queue.add_front", "queue.manage.own", "queue.manage.any"]') p
		 WHERE r.name = 'Bouncers'`,
		`INSERT INTO role_permissions (role_id, permission)
		 SELECT r.id, p.value FROM roles r, json_each('["playback.control", "queue.add", "queue.manage.any"]') p
		 WHERE r.name = 'DJs'`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	s := openStoreIn(t, dir)
	for name, want := range map[string][]access.Permission{
		"Bouncers": {access.LibraryView},
		"DJs":      {access.PlaybackControl},
		"Listener": {access.LibraryView, access.StreamFromLinks, access.PlaySound, access.AuthoriseCompanion},
	} {
		if got := roleNamed(t, s, name).Permissions; !slices.Equal(got, want) {
			t.Errorf("%s after the migration holds %v, want %v", name, got, want)
		}
	}

	// The rows themselves go, so that no later Permission of the same name
	// would bring them back.
	raw, err := sql.Open("sqlite", filepath.Join(dir, store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var left int
	if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM role_permissions WHERE permission LIKE 'queue.%'`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d queue.* rows are left in role_permissions", left)
	}
}
