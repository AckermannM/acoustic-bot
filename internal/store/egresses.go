package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"
)

// EgressPairingLifetime is how long a pairing token from Add egress works.
const EgressPairingLifetime = time.Hour

// Egress is a paired residential Egress.
type Egress struct {
	ID int64
	// Owner is the User who paired it, and OwnerName their username.
	Owner     int64
	OwnerName string
	Name      string
	CreatedAt time.Time
	// LastSeen is when its tunnel last connected, carried traffic or
	// closed; zero if it never connected.
	LastSeen  time.Time
	BytesUp   int64
	BytesDown int64
	// Paused is true while it carries no new job.
	Paused bool
}

// CreateEgressPairing issues a one-time pairing token for the User to pair
// an Egress named name, and returns it with when it expires. Only its hash
// is stored.
func (s *Store) CreateEgressPairing(ctx context.Context, userID int64, name string, now time.Time) (string, time.Time, error) {
	token := newToken()
	expires := time.Unix(now.Add(EgressPairingLifetime).Unix(), 0)
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM egress_pairings WHERE expires_at <= ?`, now.Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO egress_pairings (token_hash, user_id, name, expires_at) VALUES (?, ?, ?, ?)`,
			tokenHash(token), userID, name, expires.Unix())
		return fkErr(err)
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

// PairEgress uses up a pairing token and creates its Egress, returning it
// with the long-lived credential the Egress authenticates with. A token
// that is wrong, used or expired gives ErrNotFound.
func (s *Store) PairEgress(ctx context.Context, token string, now time.Time) (Egress, string, error) {
	cred := newToken()
	var e Egress
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var userID int64
		var name string
		err := tx.QueryRowContext(ctx, `
			DELETE FROM egress_pairings WHERE token_hash = ? AND expires_at > ? RETURNING user_id, name`,
			tokenHash(token), now.Unix()).Scan(&userID, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO egresses (owner_id, name, credential_hash, created_at) VALUES (?, ?, ?, ?)
			RETURNING id`,
			userID, name, tokenHash(cred), now.Unix()).Scan(&id); err != nil {
			return err
		}
		e, err = scanEgress(tx.QueryRowContext(ctx, egressSelect+` WHERE e.id = ?`, id))
		return err
	})
	if err != nil {
		return Egress{}, "", err
	}
	return e, cred, nil
}

// EgressByCredential returns the Egress whose credential is cred, or
// ErrNotFound.
func (s *Store) EgressByCredential(ctx context.Context, cred string) (Egress, error) {
	return scanEgress(s.db.QueryRowContext(ctx, egressSelect+` WHERE e.credential_hash = ?`, tokenHash(cred)))
}

// Egress returns one Egress, or ErrNotFound.
func (s *Store) Egress(ctx context.Context, id int64) (Egress, error) {
	return scanEgress(s.db.QueryRowContext(ctx, egressSelect+` WHERE e.id = ?`, id))
}

// Egresses returns every Egress, oldest first.
func (s *Store) Egresses(ctx context.Context) ([]Egress, error) {
	rows, err := s.db.QueryContext(ctx, egressSelect+` ORDER BY e.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Egress{}
	for rows.Next() {
		e, err := scanEgress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// DeleteEgress revokes an Egress: its credential stops working.
func (s *Store) DeleteEgress(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM egresses WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return oneRow(res)
}

// EgressSeen records that the Egress's tunnel was up at now.
func (s *Store) EgressSeen(ctx context.Context, id int64, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE egresses SET last_seen_at = ? WHERE id = ?`, now.Unix(), id)
	if err != nil {
		return err
	}
	return oneRow(res)
}

// AddEgressTraffic adds bytes sent (up) and received (down) through the
// Egress to its counters, and records it as seen at now.
func (s *Store) AddEgressTraffic(ctx context.Context, id, up, down int64, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE egresses SET bytes_up = bytes_up + ?, bytes_down = bytes_down + ?, last_seen_at = ?
		WHERE id = ?`, up, down, now.Unix(), id)
	if err != nil {
		return err
	}
	return oneRow(res)
}

const egressSelect = `
	SELECT e.id, e.owner_id, u.username, e.name, e.created_at, e.last_seen_at, e.bytes_up, e.bytes_down, e.paused
	FROM egresses e JOIN users u ON u.id = e.owner_id`

func scanEgress(row interface{ Scan(...any) error }) (Egress, error) {
	var e Egress
	var created int64
	var seen sql.NullInt64
	err := row.Scan(&e.ID, &e.Owner, &e.OwnerName, &e.Name, &created, &seen, &e.BytesUp, &e.BytesDown, &e.Paused)
	if errors.Is(err, sql.ErrNoRows) {
		return Egress{}, ErrNotFound
	}
	if err != nil {
		return Egress{}, err
	}
	e.CreatedAt = time.Unix(created, 0)
	if seen.Valid {
		e.LastSeen = time.Unix(seen.Int64, 0)
	}
	return e, nil
}

// newToken returns a random secret, for a link, a session or an Egress:
// 256 bits, base64url-encoded. Only its hash is stored.
func newToken() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw) // never fails (crypto/rand)
	return base64.RawURLEncoding.EncodeToString(raw)
}

// oneRow returns ErrNotFound unless res changed a row.
func oneRow(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// AnyEgress reports whether the Host has any Egress paired.
func (s *Store) AnyEgress(ctx context.Context) (bool, error) {
	var paired bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM egresses)`).Scan(&paired)
	return paired, err
}
