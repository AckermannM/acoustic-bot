package store_test

import (
	"crypto/sha256"
	"database/sql"
	"errors"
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
	"github.com/AckermannM/acoustic-bot/internal/voice"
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

func TestInstancesAndServerGroupGrantsFromBeforeVoicePlatformsAreTeamSpeaks(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db := openRaw(t, dir)
	migrateTo(t, db, 23)
	for _, q := range []string{
		`INSERT INTO instances (id, name, nickname, server_address, server_password, channel_id, identity_secret, identity_public, connected, created_at)
		 VALUES (1, 'Lounge', 'Lounge Bot', 'ts.example.org', 'pw', '7', 'secret', 'uid=', 1, 0)`,
		`INSERT INTO grants (role_id, voice_server, server_group, instance_id, created_at)
		 SELECT id, 'ts.example.org:9987', 9, 1, 0 FROM roles WHERE shipped = 'curator'`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	s := openStoreIn(t, dir)
	in, err := s.Instance(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := (store.InstanceIdentity{Platform: voice.TeamSpeak3, Secret: "secret", Public: "uid="}); in.Identity != want {
		t.Errorf("identity after the upgrade = %+v, want %+v", in.Identity, want)
	}
	if !in.Connected || in.Settings.ServerAddress != "ts.example.org" || in.Settings.ServerPassword != "pw" || in.Settings.ChannelID != "7" {
		t.Errorf("Instance after the upgrade = %+v, want its settings kept", in)
	}

	grants, err := s.Grants(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The Guests' Host-wide Guest Role, and the server group's.
	if len(grants) != 2 || grants[0].Subject != (access.Subject{Kind: access.SubjectGuests}) ||
		grants[1].Subject != (access.Subject{Kind: access.SubjectServerGroup, Platform: voice.TeamSpeak3, VoiceServer: "ts.example.org:9987", ServerGroup: 9}) {
		t.Fatalf("Grants after the upgrade = %+v", grants)
	}
	policy, err := s.Policy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	member := access.Principal{ServerGroups: []int64{9}}
	on := access.Instance{ID: in.ID, Platform: in.Identity.Platform, VoiceServer: in.Settings.ServerAddress}
	if !policy.On(member, on).Has(access.PlaybackControl) {
		t.Error("the server group lost its Role on its Instance")
	}
	on.Platform = voice.Fluxer
	if policy.On(member, on).Has(access.PlaybackControl) {
		t.Error("the server group's Role applies on another Voice platform")
	}
}

func TestVoiceIdentitiesFromBeforeTheUpgradeAreTeamSpeaks(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db := openRaw(t, dir)
	migrateTo(t, db, 25)
	for _, q := range []string{
		`INSERT INTO users (id, username, password_hash, owner, created_at) VALUES (1, 'alice', 'h', 1, 0), (2, 'bob', 'h', 0, 0)`,
		`INSERT INTO voice_identities (id, user_id, uid, created_at) VALUES (3, 1, 'uid-alice=', 100), (7, 2, 'uid-bob=', 200), (8, 2, '501', 300)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	s := openStoreIn(t, dir)
	all, err := s.VoiceIdentities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.VoiceIdentity{
		{ID: 3, User: 1, IdentityKey: voice.IdentityKey{Platform: voice.TeamSpeak3, UID: "uid-alice="}, CreatedAt: time.Unix(100, 0)},
		{ID: 7, User: 2, IdentityKey: voice.IdentityKey{Platform: voice.TeamSpeak3, UID: "uid-bob="}, CreatedAt: time.Unix(200, 0)},
		{ID: 8, User: 2, IdentityKey: voice.IdentityKey{Platform: voice.TeamSpeak3, UID: "501"}, CreatedAt: time.Unix(300, 0)},
	}
	if !slices.Equal(all, want) {
		t.Errorf("Voice identities after the upgrade = %+v, want %+v", all, want)
	}
	// They are recognised as before, on any TeamSpeak server and nowhere else.
	if u, err := s.UserByVoiceIdentity(ctx, voice.TeamSpeak3.IdentityKey("ts.example.org", "501")); err != nil || u.Username != "bob" {
		t.Errorf("501 on TeamSpeak = %+v, %v; want bob", u, err)
	}
	if u, err := s.UserByVoiceIdentity(ctx, voice.Fluxer.IdentityKey("https://fluxer.example.org", "501")); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("501 on Fluxer = %+v, %v; want nobody", u, err)
	}
	// They still go with their User.
	if err := s.DeleteUser(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.VoiceIdentities(ctx); len(all) != 1 {
		t.Errorf("after deleting bob: %+v, want alice's alone", all)
	}
}
