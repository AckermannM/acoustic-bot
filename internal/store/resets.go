package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// CreatePasswordReset issues a one-time password-reset token for the
// User, in place of any earlier one, and returns it. Only its hash is
// stored. It returns ErrNotFound for an unknown User.
func (s *Store) CreatePasswordReset(ctx context.Context, userID int64, now, expires time.Time) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM password_resets WHERE expires_at <= ?`, now.Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO password_resets (token_hash, user_id, expires_at) VALUES (?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET token_hash = excluded.token_hash, expires_at = excluded.expires_at`,
			tokenHash(token), userID, expires.Unix())
		return fkErr(err)
	})
	return token, err
}

// ResetPassword uses up a password-reset token, gives its User the
// password hash and ends all their sessions. It returns the User, or
// ErrNotFound for a token that is wrong, used or expired.
func (s *Store) ResetPassword(ctx context.Context, token, passwordHash string, now time.Time) (User, error) {
	var u User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var userID int64
		err := tx.QueryRowContext(ctx, `
			DELETE FROM password_resets WHERE token_hash = ? AND expires_at > ? RETURNING user_id`,
			tokenHash(token), now.Unix()).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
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
