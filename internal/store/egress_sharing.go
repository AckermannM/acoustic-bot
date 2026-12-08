package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// EgressUseRetention is how long the usage log keeps a job.
const EgressUseRetention = 30 * 24 * time.Hour

// ErrShareWithOwner is returned for sharing an Egress with the User who
// paired it, who uses it anyway.
var ErrShareWithOwner = errors.New("store: an Egress is its owner's already")

// EgressShare lets one User use someone else's Egress.
type EgressShare struct {
	Egress int64
	// User is who it is shared with, and Username their username.
	User     int64
	Username string
	// MaxDownloads and MaxMB bound the User's jobs through the Egress per
	// rolling day, and the MB (10^6 bytes) they carry; 0 is unlimited.
	MaxDownloads int
	MaxMB        int
	CreatedAt    time.Time
}

// EgressAccess is an Egress a User may use: their own, or one shared with
// them, with how much they used it lately.
type EgressAccess struct {
	Egress
	// Own is true for the User's own Egress; Share is how it is shared
	// with them otherwise.
	Own   bool
	Share EgressShare
	// Downloads and Bytes are the User's jobs through it since the time
	// asked about, and what they carried.
	Downloads int
	Bytes     int64
}

// EgressUse is one job in an Egress's usage log.
type EgressUse struct {
	ID     int64
	Egress int64
	// User is who asked for it, 0 if no User did or they are deleted; Who
	// is their username then, or what the job was for.
	User int64
	Who  string
	// Purpose, when starting a job, says what it was for; the usage log
	// shows it in Who after the User's name.
	Purpose string
	URL     string
	At      time.Time
	// Bytes is what the job carried both ways, once it ended.
	Bytes int64
}

// SetEgressPaused pauses an Egress, so it carries no new job, or resumes
// it.
func (s *Store) SetEgressPaused(ctx context.Context, id int64, paused bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE egresses SET paused = ? WHERE id = ?`, paused, id)
	if err != nil {
		return err
	}
	return oneRow(res)
}

// ShareEgress shares an Egress with a User, or changes the share's quota.
// It returns ErrNotFound for an unknown Egress or User, and
// ErrShareWithOwner for the Egress's owner.
func (s *Store) ShareEgress(ctx context.Context, sh EgressShare) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var owner int64
		err := tx.QueryRowContext(ctx, `SELECT owner_id FROM egresses WHERE id = ?`, sh.Egress).Scan(&owner)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if owner == sh.User {
			return ErrShareWithOwner
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO egress_shares (egress_id, user_id, max_downloads, max_mb, created_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (egress_id, user_id) DO UPDATE
			SET max_downloads = excluded.max_downloads, max_mb = excluded.max_mb`,
			sh.Egress, sh.User, nullIfZero(sh.MaxDownloads), nullIfZero(sh.MaxMB), time.Now().Unix())
		return fkErr(err)
	})
}

// UnshareEgress revokes an Egress's share with a User, or returns
// ErrNotFound.
func (s *Store) UnshareEgress(ctx context.Context, egressID, userID int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM egress_shares WHERE egress_id = ? AND user_id = ?`, egressID, userID)
	if err != nil {
		return err
	}
	return oneRow(res)
}

// EgressShares returns who an Egress is shared with, by username.
func (s *Store) EgressShares(ctx context.Context, egressID int64) ([]EgressShare, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT sh.egress_id, sh.user_id, u.username, sh.max_downloads, sh.max_mb, sh.created_at
		FROM egress_shares sh JOIN users u ON u.id = sh.user_id
		WHERE sh.egress_id = ? ORDER BY u.username`, egressID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EgressShare{}
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func scanShare(row interface{ Scan(...any) error }) (EgressShare, error) {
	var sh EgressShare
	var maxDownloads, maxMB sql.NullInt64
	var created int64
	if err := row.Scan(&sh.Egress, &sh.User, &sh.Username, &maxDownloads, &maxMB, &created); err != nil {
		return EgressShare{}, err
	}
	sh.MaxDownloads, sh.MaxMB = int(maxDownloads.Int64), int(maxMB.Int64)
	sh.CreatedAt = time.Unix(created, 0)
	return sh, nil
}

// UsableEgresses returns the Egresses a User may use, paused or not: their
// own first, then those shared with them, each oldest first, with the
// User's jobs through them since since.
func (s *Store) UsableEgresses(ctx context.Context, userID int64, since time.Time) ([]EgressAccess, error) {
	var out []EgressAccess
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		own, err := tx.QueryContext(ctx, egressSelect+` WHERE e.owner_id = ? ORDER BY e.id`, userID)
		if err != nil {
			return err
		}
		defer own.Close()
		for own.Next() {
			e, err := scanEgress(own)
			if err != nil {
				return err
			}
			out = append(out, EgressAccess{Egress: e, Own: true})
		}
		if err := own.Err(); err != nil {
			return err
		}
		shared, err := tx.QueryContext(ctx, `
			SELECT sh.egress_id, sh.user_id, u.username, sh.max_downloads, sh.max_mb, sh.created_at
			FROM egress_shares sh JOIN users u ON u.id = sh.user_id
			WHERE sh.user_id = ? ORDER BY sh.egress_id`, userID)
		if err != nil {
			return err
		}
		defer shared.Close()
		var shares []EgressShare
		for shared.Next() {
			sh, err := scanShare(shared)
			if err != nil {
				return err
			}
			shares = append(shares, sh)
		}
		if err := shared.Err(); err != nil {
			return err
		}
		for _, sh := range shares {
			e, err := scanEgress(tx.QueryRowContext(ctx, egressSelect+` WHERE e.id = ?`, sh.Egress))
			if err != nil {
				return err
			}
			out = append(out, EgressAccess{Egress: e, Share: sh})
		}
		for i := range out {
			if err := tx.QueryRowContext(ctx, `
				SELECT count(*), coalesce(sum(bytes), 0) FROM egress_uses
				WHERE egress_id = ? AND user_id = ? AND at >= ?`,
				out[i].ID, userID, since.Unix()).Scan(&out[i].Downloads, &out[i].Bytes); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// StartEgressUse adds a job to an Egress's usage log, with no bytes yet,
// and returns its ID. Who is the User's username for a User's job.
func (s *Store) StartEgressUse(ctx context.Context, u EgressUse) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO egress_uses (egress_id, user_id, who, url, at)
		VALUES (?, ?, coalesce((SELECT username FROM users WHERE id = ?), ?) || ?, ?, ?)
		RETURNING id`,
		u.Egress, nullIfZero(u.User), u.User, u.Who, purposeSuffix(u.Purpose), u.URL, u.At.Unix()).Scan(&id)
	return id, fkErr(err)
}

// purposeSuffix is what follows the name in a usage log entry for a job
// with purpose.
func purposeSuffix(purpose string) string {
	if purpose == "" {
		return ""
	}
	return " (" + purpose + ")"
}

// FinishEgressUse records what a job in the usage log carried.
func (s *Store) FinishEgressUse(ctx context.Context, id, bytes int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE egress_uses SET bytes = ? WHERE id = ?`, bytes, id)
	if err != nil {
		return err
	}
	return oneRow(res)
}

// EgressUses returns an Egress's usage log, newest first.
func (s *Store) EgressUses(ctx context.Context, egressID int64) ([]EgressUse, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, egress_id, user_id, who, url, at, bytes FROM egress_uses
		WHERE egress_id = ? ORDER BY at DESC, id DESC`, egressID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EgressUse{}
	for rows.Next() {
		var u EgressUse
		var user sql.NullInt64
		var at int64
		if err := rows.Scan(&u.ID, &u.Egress, &user, &u.Who, &u.URL, &at, &u.Bytes); err != nil {
			return nil, err
		}
		u.User, u.At = user.Int64, time.Unix(at, 0)
		out = append(out, u)
	}
	return out, rows.Err()
}

// PruneEgressUses deletes the usage log's jobs older at now than
// EgressUseRetention.
func (s *Store) PruneEgressUses(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM egress_uses WHERE at < ?`, now.Add(-EgressUseRetention).Unix())
	return err
}

// nullIfZero stores 0 as null.
func nullIfZero[T int | int64](n T) any {
	if n == 0 {
		return nil
	}
	return n
}
