package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"
)

// ResetKind says how a password-reset link came about.
type ResetKind string

// The kinds of password-reset link.
const (
	// ResetIssued is issued by a User manager, to pass on by hand.
	ResetIssued ResetKind = "issued"
	// ResetByEmail is sent by email from the sign-in form.
	ResetByEmail ResetKind = "email"
	// ResetByChat is sent in chat by !reset.
	ResetByChat ResetKind = "chat"
)

// ErrResetRefused refuses a password-reset link of a kind the caller
// refuses. The link is kept.
var ErrResetRefused = errors.New("this kind of reset link is refused")

// CreatePasswordReset issues a one-time password-reset token of kind for
// the User, in place of any earlier one, and returns it. Only its hash is
// stored. It returns ErrNotFound for an unknown User.
func (s *Store) CreatePasswordReset(ctx context.Context, userID int64, kind ResetKind, now, expires time.Time) (string, error) {
	token := newToken()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM password_resets WHERE expires_at <= ?`, now.Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO password_resets (token_hash, user_id, expires_at, kind) VALUES (?, ?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET
				token_hash = excluded.token_hash, expires_at = excluded.expires_at, kind = excluded.kind`,
			tokenHash(token), userID, expires.Unix(), kind)
		return fkErr(err)
	})
	return token, err
}

// ResetPassword uses up a password-reset token, gives its User the
// password hash and ends all their sessions. It returns the User,
// ErrNotFound for a token that is wrong, used or expired, or
// ErrResetRefused, keeping the token, for one of the refused kinds.
func (s *Store) ResetPassword(ctx context.Context, token, passwordHash string, now time.Time, refused ...ResetKind) (User, error) {
	var u User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var (
			userID int64
			kind   ResetKind
		)
		err := tx.QueryRowContext(ctx, `
			SELECT user_id, kind FROM password_resets WHERE token_hash = ? AND expires_at > ?`,
			tokenHash(token), now.Unix()).Scan(&userID, &kind)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if slices.Contains(refused, kind) {
			return ErrResetRefused
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM password_resets WHERE token_hash = ?`, tokenHash(token)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID); err != nil {
			return err
		}
		u, err = scanUser(tx.QueryRowContext(ctx, `
			SELECT id, username, password_hash, owner, created_at FROM users WHERE id = ?`, userID))
		return err
	})
	return u, err
}
