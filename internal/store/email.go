package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrEmailTaken is returned when another User has the email address.
var ErrEmailTaken = errors.New("store: another User has that email address")

// Email is a User's email address: the confirmed one, and one waiting for
// its confirmation link to be opened. Either may be "".
type Email struct {
	Address string
	Pending string
}

// UserEmail returns the User's email address, confirmed and pending.
func (s *Store) UserEmail(ctx context.Context, userID int64, now time.Time) (Email, error) {
	var e Email
	err := s.db.QueryRowContext(ctx, `
		SELECT coalesce(u.email, ''), coalesce(c.email, '')
		FROM users u LEFT JOIN email_confirmations c ON c.user_id = u.id AND c.expires_at > ?
		WHERE u.id = ?`, now.Unix(), userID).Scan(&e.Address, &e.Pending)
	if errors.Is(err, sql.ErrNoRows) {
		return Email{}, ErrNotFound
	}
	return e, err
}

// UserByEmail returns the User whose confirmed address is email, ignoring
// case.
func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `
		SELECT id, username, password_hash, owner, created_at
		FROM users WHERE email = ?`, email))
}

// StartEmailChange records email as the User's pending address, in place
// of any earlier one, and returns the token of the link that confirms it.
// Only its hash is stored. It returns ErrEmailTaken if another User has
// the address.
func (s *Store) StartEmailChange(ctx context.Context, userID int64, email string, now, expires time.Time) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		var taken bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM users WHERE email = ? AND id <> ?)`, email, userID).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return ErrEmailTaken
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM email_confirmations WHERE expires_at <= ?`, now.Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO email_confirmations (token_hash, user_id, email, expires_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET token_hash = excluded.token_hash,
				email = excluded.email, expires_at = excluded.expires_at`,
			tokenHash(token), userID, email, expires.Unix())
		return fkErr(err)
	})
	return token, err
}

// ConfirmEmail uses up a confirmation token and makes its address the
// User's. It returns ErrNotFound for a token that is wrong, used or
// expired, and ErrEmailTaken if another User confirmed the address first.
func (s *Store) ConfirmEmail(ctx context.Context, token string, now time.Time) (User, error) {
	var u User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var userID int64
		var email string
		err := tx.QueryRowContext(ctx, `
			DELETE FROM email_confirmations WHERE token_hash = ? AND expires_at > ?
			RETURNING user_id, email`, tokenHash(token), now.Unix()).Scan(&userID, &email)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET email = ? WHERE id = ?`, email, userID); err != nil {
			if isUnique(err) {
				return ErrEmailTaken
			}
			return err
		}
		u, err = scanUser(tx.QueryRowContext(ctx, `
			SELECT id, username, password_hash, owner, created_at FROM users WHERE id = ?`, userID))
		return err
	})
	return u, err
}

// RemoveEmail forgets the User's email address, confirmed and pending.
func (s *Store) RemoveEmail(ctx context.Context, userID int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM email_confirmations WHERE user_id = ?`, userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE users SET email = NULL WHERE id = ?`, userID)
		return err
	})
}
