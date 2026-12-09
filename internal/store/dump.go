package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
)

// dumpScrub says, for every table, what a dump removes from it: the
// statements run on the copy, or none to keep the table as it is. Dump
// refuses a table missing here, so a migration that adds one has to
// decide whether it holds secrets.
var dumpScrub = map[string][]string{
	// Settings are kept, the SMTP password isn't.
	"settings": {`UPDATE settings SET value = json_remove(value, '$.password') WHERE key = '` + string(SettingSMTP) + `' AND json_valid(value)`},
	// Usernames, email addresses and Owners are kept; passwords, even
	// hashed, aren't.
	"users": {`UPDATE users SET password_hash = ''`},
	// The Voice server and channel passwords and each Instance's private
	// identity are the Instance's login.
	"instances": {`UPDATE instances SET server_password = '', channel_password = '', identity_secret = ''`},
	// Tokens, kept hashed, that sign in or prove something.
	"sessions":            {`DELETE FROM sessions`},
	"password_resets":     {`DELETE FROM password_resets`},
	"email_confirmations": {`DELETE FROM email_confirmations`},
	"invites":             {`DELETE FROM invites`},
	"link_codes":          {`DELETE FROM link_codes`},
	"egress_pairings":     {`DELETE FROM egress_pairings`},
	// An Egress is kept, its credential isn't: random bytes take the
	// place of its hash, which is unique and can't be empty.
	"egresses": {`UPDATE egresses SET credential_hash = randomblob(32)`},
	// So is a Companion App grant, without its token.
	"app_grants": {`UPDATE app_grants SET token_hash = randomblob(32)`},

	"tracks":           nil,
	"folders":          nil,
	"playlists":        nil,
	"playlist_tracks":  nil,
	"stations":         nil,
	"sounds":           nil,
	"roles":            nil,
	"role_permissions": nil,
	"grants":           nil,
	"voice_identities": nil,
	"activity":         nil,
	"sinusbot_imports": nil,
	"egress_shares":    nil,
	"egress_uses":      nil,

	"app_grant_instances": nil,
}

// Dump writes a copy of the database to path, a file that must not exist
// yet, without secrets: no passwords or password hashes, no tokens or
// their hashes, no Egress credentials and no Instance identities. The
// copy is a plain SQLite database, readable without acoustic-bot, but no
// Host can take it over as it is: nobody could sign in.
func (s *Store) Dump(ctx context.Context, path string) error {
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return fmt.Errorf("copy the database: %w", err)
	}
	if err := scrub(ctx, path); err != nil {
		_ = os.Remove(path) // a copy with its secrets left in must not stay
		return err
	}
	return nil
}

// scrub removes the secrets from the copy at path, and the free pages
// that would still hold them.
func scrub(ctx context.Context, path string) error {
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=foreign_keys(0)"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	// One connection: the pragma and VACUUM apply to it.
	db.SetMaxOpenConns(1)
	copied := &Store{db: db}

	tables, err := tableNames(ctx, db)
	if err != nil {
		return err
	}
	var unknown []string
	for _, t := range tables {
		if _, ok := dumpScrub[t]; !ok {
			unknown = append(unknown, t)
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("dump: no rule for table %s", strings.Join(unknown, ", "))
	}
	err = copied.inTx(ctx, func(tx *sql.Tx) error {
		for _, t := range tables {
			for _, stmt := range dumpScrub[t] {
				if _, err := tx.ExecContext(ctx, stmt); err != nil {
					return fmt.Errorf("dump: scrub %s: %w", t, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// A single file, without a -wal beside it, and rewritten so that no
	// free page keeps what was just removed.
	if _, err := db.ExecContext(ctx, `PRAGMA journal_mode = DELETE`); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `VACUUM`); err != nil {
		return fmt.Errorf("dump: compact: %w", err)
	}
	return db.Close()
}

func tableNames(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return out, rows.Err()
}
