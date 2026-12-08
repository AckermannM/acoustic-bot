package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"
)

// Invite lets one person create their own User, by a link shown to the
// User who made it or sent to an email address.
type Invite struct {
	ID int64
	// Email is the address the invite was sent to; "" for a link.
	Email     string
	CreatedBy int64
	CreatedAt time.Time
	ExpiresAt time.Time
}

// newToken returns a random token for a link: 256 bits, URL-safe.
func newToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// CreateInvite issues an invite, to email or ("") by link, and returns it
// with its token, which is shown once: only its hash is stored. Expired
// invites are cleared out on the way.
func (s *Store) CreateInvite(ctx context.Context, email string, by int64, now, expires time.Time) (Invite, string, error) {
	token, err := newToken()
	if err != nil {
		return Invite{}, "", err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM invites WHERE expires_at <= ?`, now.Unix()); err != nil {
		return Invite{}, "", err
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO invites (token_hash, email, created_by, created_at, expires_at)
		VALUES (?, NULLIF(?, ''), ?, ?, ?)`,
		tokenHash(token), email, by, now.Unix(), expires.Unix())
	if err != nil {
		return Invite{}, "", fkErr(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Invite{}, "", err
	}
	return Invite{
		ID: id, Email: email, CreatedBy: by,
		CreatedAt: time.Unix(now.Unix(), 0), ExpiresAt: time.Unix(expires.Unix(), 0),
	}, token, nil
}

// Invites returns the invites not yet used or expired by now, oldest
// first.
func (s *Store) Invites(ctx context.Context, now time.Time) ([]Invite, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, coalesce(email, ''), coalesce(created_by, 0), created_at, expires_at
		FROM invites WHERE expires_at > ? ORDER BY id`, now.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invite{}
	for rows.Next() {
		var in Invite
		var created, expires int64
		if err := rows.Scan(&in.ID, &in.Email, &in.CreatedBy, &created, &expires); err != nil {
			return nil, err
		}
		in.CreatedAt, in.ExpiresAt = time.Unix(created, 0), time.Unix(expires, 0)
		out = append(out, in)
	}
	return out, rows.Err()
}

// DeleteInvite revokes an invite, or returns ErrNotFound.
func (s *Store) DeleteInvite(ctx context.Context, id int64) error {
	return deleteOne(ctx, s.db, `DELETE FROM invites WHERE id = ?`, id)
}

// AcceptInvite uses up the invite whose token is token and creates a User
// who isn't an Owner. An invite sent by email gives the User that address,
// confirmed by the invite reaching them, unless another User has it. It
// returns ErrNotFound for a token that is wrong, used or expired, and
// ErrUsernameTaken, leaving the invite unused, for a taken username.
func (s *Store) AcceptInvite(ctx context.Context, token, username, passwordHash string, now time.Time) (User, error) {
	var u User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var email sql.NullString
		err := tx.QueryRowContext(ctx, `
			DELETE FROM invites WHERE token_hash = ? AND expires_at > ? RETURNING email`,
			tokenHash(token), now.Unix()).Scan(&email)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO users (username, password_hash, owner, created_at, email)
			VALUES (?1, ?2, 0, ?3, (SELECT ?4 WHERE NOT EXISTS (SELECT 1 FROM users WHERE email = ?4)))`,
			username, passwordHash, now.Unix(), email)
		if err != nil {
			return usernameErr(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		u = User{ID: id, Username: username, PasswordHash: passwordHash, CreatedAt: time.Unix(now.Unix(), 0)}
		return nil
	})
	return u, err
}
