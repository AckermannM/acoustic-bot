package store_test

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

// TestDumpKeepsTheDataButNoSecrets fills a Host with every kind of secret
// it keeps and checks that the dump has the Library and none of them.
func TestDumpKeepsTheDataButNoSecrets(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db := openStoreIn(t, dir)

	owner, err := db.CreateFirstOwner(ctx, "alice", "$argon2id$PASSWORD-HASH", now)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := db.CreateFolder(ctx, "Rock", 0, owner.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateTrack(ctx, strings.Repeat("a", 64), folder.ID, store.TrackMeta{Title: "Song", Artist: "Band"}, owner.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateSession(ctx, owner.ID, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePasswordReset(ctx, owner.ID, store.ResetIssued, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.StartEmailChange(ctx, owner.ID, "alice@example.org", now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.CreateInvite(ctx, "bob@example.org", owner.ID, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.CreateLinkCode(ctx, owner.ID, now); err != nil {
		t.Fatal(err)
	}
	pairing, _, err := db.CreateEgressPairing(ctx, owner.ID, "Home", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.PairEgress(ctx, pairing, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.CreateEgressPairing(ctx, owner.ID, "Spare", now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateInstance(ctx, store.InstanceSettings{
		Name: "Main", Nickname: "bot", ServerAddress: "ts.example.org",
		ServerPassword: "SERVER-PASSWORD", ChannelPassword: "CHANNEL-PASSWORD", CommandPrefix: "!",
	}, store.InstanceIdentity{Secret: "IDENTITY-SECRET", Public: "uid="}, now); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting(ctx, "smtp", map[string]any{"host": "mail.example.org", "username": "bot", "password": "SMTP-PASSWORD"}); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "acoustic-bot.db")
	if err := db.Dump(ctx, path); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"PASSWORD-HASH", "SERVER-PASSWORD", "CHANNEL-PASSWORD", "IDENTITY-SECRET", "SMTP-PASSWORD"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Errorf("the dump holds %s", secret)
		}
	}

	dump, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer dump.Close()
	count := func(query string) int {
		t.Helper()
		var n int
		if err := dump.QueryRowContext(ctx, query).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}
	for _, table := range []string{"sessions", "password_resets", "email_confirmations", "invites", "link_codes", "egress_pairings"} {
		if n := count("SELECT count(*) FROM " + table); n != 0 {
			t.Errorf("the dump has %d rows in %s, want none", n, table)
		}
	}
	if n := count(`SELECT count(*) FROM egresses e WHERE e.name = 'Home'`); n != 1 {
		t.Errorf("the dump has %d Egresses named Home, want it kept", n)
	}
	var credential []byte
	if err := dump.QueryRowContext(ctx, `SELECT credential_hash FROM egresses`).Scan(&credential); err != nil {
		t.Fatal(err)
	}
	var live []byte
	if err := openRaw(t, dir).QueryRowContext(ctx, `SELECT credential_hash FROM egresses`).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(credential, live) || bytes.Contains(raw, live) {
		t.Error("the dump holds the Egress's credential hash")
	}
	if n := count(`SELECT count(*) FROM tracks WHERE title = 'Song' AND artist = 'Band'`); n != 1 {
		t.Errorf("the dump has %d Tracks named Song, want the Library kept", n)
	}
	if n := count(`SELECT count(*) FROM users WHERE username = 'alice' AND owner = 1`); n != 1 {
		t.Errorf("the dump has %d Owners named alice, want the Users kept", n)
	}
	var smtp string
	if err := dump.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'smtp'`).Scan(&smtp); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(smtp, "mail.example.org") {
		t.Errorf("SMTP settings = %s, want the server kept", smtp)
	}
}

// TestDumpRefusesATableItHasNoRuleFor makes a new table a decision: a
// table nobody said is free of secrets stays out of every dump.
func TestDumpRefusesATableItHasNoRuleFor(t *testing.T) {
	dir := t.TempDir()
	db := openStoreIn(t, dir)
	if _, err := openRaw(t, dir).ExecContext(t.Context(), `CREATE TABLE api_keys (key TEXT)`); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "acoustic-bot.db")
	err := db.Dump(t.Context(), path)
	if err == nil || !strings.Contains(err.Error(), "api_keys") {
		t.Errorf("err = %v, want one naming api_keys", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the refused dump is left at %s", path)
	}
}
