package store_test

import (
	"crypto/sha256"
	"database/sql"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/store/migrate"
)

// openRaw opens the database in dir without migrating it, closing it when
// the test ends.
func openRaw(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// migrateTo brings db up to the migration numbered last, and no further.
func migrateTo(t *testing.T, db *sql.DB, last int) {
	t.Helper()
	all := os.DirFS("migrations")
	names, err := fs.Glob(all, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	older := fstest.MapFS{}
	for _, n := range names {
		// Migration files start with their four-digit number.
		if v, err := strconv.Atoi(n[:4]); err != nil || v > last {
			continue
		}
		b, err := fs.ReadFile(all, n)
		if err != nil {
			t.Fatal(err)
		}
		older[n] = &fstest.MapFile{Data: b}
	}
	if err := migrate.Run(t.Context(), db, older); err != nil {
		t.Fatal(err)
	}
}

func TestResetLinksFromBeforeTheUpgradeCountAsIssuedByAUserManager(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db := openRaw(t, dir)
	migrateTo(t, db, 21)
	const token = "from-before-the-upgrade"
	hash := sha256.Sum256([]byte(token))
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users (id, username, password_hash, owner, created_at) VALUES (1, 'bob', 'h', 0, 0)`, nil},
		{`INSERT INTO password_resets (token_hash, user_id, expires_at) VALUES (?, 1, ?)`, []any{hash[:], time.Now().Add(time.Hour).Unix()}},
	} {
		if _, err := db.ExecContext(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}

	s := openStoreIn(t, dir)
	if _, err := s.ResetPassword(ctx, token, "h2", time.Now(), store.ResetByEmail); err != nil {
		t.Errorf("a link from before the upgrade, with emailed links refused: %v", err)
	}
}

func TestQueuePermissionsAreRemovedAndNeverBecomePlaybackControl(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db := openRaw(t, dir)
	migrateTo(t, db, 11)
	// Bouncers could queue without playback control; DJs had both.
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
	var left int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM role_permissions WHERE permission LIKE 'queue.%'`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d queue.* rows are left in role_permissions", left)
	}
}
