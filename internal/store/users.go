package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrNotFound is returned when the User, session or Instance asked for
// doesn't exist.
var ErrNotFound = errors.New("store: not found")

// ErrHasUsers is returned by CreateFirstOwner once the Host has a User.
var ErrHasUsers = errors.New("store: the Host already has Users")

// ErrUsernameTaken is returned when another User has the same username,
// ignoring case.
var ErrUsernameTaken = errors.New("store: username taken")

// ErrLastOwner is returned when removing or demoting the Host's last
// Owner.
var ErrLastOwner = errors.New("store: the last Owner can't be removed")

// User is a person with an account on the Host.
type User struct {
	ID           int64
	Username     string
	PasswordHash string
	Owner        bool
	CreatedAt    time.Time
}

// HasUsers reports whether any User exists. A Host without Users is fresh
// and waits for its first Owner.
func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var has bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&has)
	return has, err
}

// CreateFirstOwner creates the Host's first User as an Owner. It returns
// ErrHasUsers if any User exists, so of several concurrent calls only one
// succeeds.
func (s *Store) CreateFirstOwner(ctx context.Context, username, passwordHash string, now time.Time) (User, error) {
	// One statement, so the check and the insert can't interleave with
	// another writer: SQLite takes the write lock before it runs.
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO users (username, password_hash, owner, created_at)
		SELECT ?, ?, 1, ?
		WHERE NOT EXISTS (SELECT 1 FROM users)`,
		username, passwordHash, now.Unix())
	if err != nil {
		return User{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return User{}, err
	} else if n == 0 {
		return User{}, ErrHasUsers
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	return User{ID: id, Username: username, PasswordHash: passwordHash, Owner: true, CreatedAt: time.Unix(now.Unix(), 0)}, nil
}

// CreateUser creates a User who isn't an Owner.
func (s *Store) CreateUser(ctx context.Context, username, passwordHash string, now time.Time) (User, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO users (username, password_hash, owner, created_at)
		VALUES (?, ?, 0, ?)`,
		username, passwordHash, now.Unix())
	if err != nil {
		return User{}, usernameErr(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	return User{ID: id, Username: username, PasswordHash: passwordHash, CreatedAt: time.Unix(now.Unix(), 0)}, nil
}

// usernameErr turns a unique-constraint violation into ErrUsernameTaken.
func usernameErr(err error) error {
	if isUnique(err) {
		return ErrUsernameTaken
	}
	return err
}

// isUnique reports whether err is a unique-constraint violation.
func isUnique(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

// Users returns every User, oldest first.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, username, password_hash, owner, created_at FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// User returns the User with that ID.
func (s *Store) User(ctx context.Context, id int64) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `
		SELECT id, username, password_hash, owner, created_at
		FROM users WHERE id = ?`, id))
}

// otherOwnerLeft is a condition, for a statement on the users row about
// to stop being an Owner, that holds unless that row is the last Owner.
// Being part of the statement, it can't interleave with another writer.
const otherOwnerLeft = `(owner = 0 OR (SELECT count(*) FROM users WHERE owner = 1) > 1)`

// SetOwner makes the User an Owner or not. Demoting the last Owner is
// refused with ErrLastOwner.
func (s *Store) SetOwner(ctx context.Context, id int64, owner bool) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE users SET owner = ?1 WHERE id = ?2 AND (?1 = 1 OR `+otherOwnerLeft+`)`, owner, id)
	return s.lastOwnerErr(ctx, id, res, err)
}

// DeleteUser deletes the User with their sessions and Grants; the Tracks
// they added stay. Deleting the last Owner is refused with ErrLastOwner.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ? AND `+otherOwnerLeft, id)
	return s.lastOwnerErr(ctx, id, res, err)
}

// lastOwnerErr explains why a statement guarded by otherOwnerLeft changed
// no row: the User doesn't exist, or is the last Owner.
func (s *Store) lastOwnerErr(ctx context.Context, id int64, res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	if _, err := s.User(ctx, id); err != nil {
		return err
	}
	return ErrLastOwner
}

// UserByUsername returns the User with that username, ignoring case.
func (s *Store) UserByUsername(ctx context.Context, username string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `
		SELECT id, username, password_hash, owner, created_at
		FROM users WHERE username = ?`, username))
}

// CreateSession starts a sign-in session for the User and returns its
// token, which is shown once: only its hash is stored. Expired sessions are
// cleared out on the way.
func (s *Store) CreateSession(ctx context.Context, userID int64, now, expires time.Time) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
		return "", err
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, created_at, expires_at)
		VALUES (?, ?, ?, ?)`,
		tokenHash(token), userID, now.Unix(), expires.Unix()); err != nil {
		return "", err
	}
	return token, nil
}

// SessionUser returns the User whose session token is token, if the session
// hasn't expired by now.
func (s *Store) SessionUser(ctx context.Context, token string, now time.Time) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `
		SELECT u.id, u.username, u.password_hash, u.owner, u.created_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`,
		tokenHash(token), now.Unix()))
}

// DeleteSession ends the session with that token. Ending an unknown session
// is not an error.
func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash(token))
	return err
}

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var created int64
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Owner, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u.CreatedAt = time.Unix(created, 0)
	return u, nil
}
