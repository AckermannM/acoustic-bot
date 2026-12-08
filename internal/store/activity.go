package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/activity"
)

// RecordActivity adds e to the activity log. Its ID is ignored, and a
// UserID of 0 means someone who isn't a User; ErrNotFound means no User has
// that ID.
func (s *Store) RecordActivity(ctx context.Context, e activity.Entry) error {
	var user sql.NullInt64
	if e.UserID != 0 {
		user = sql.NullInt64{Int64: e.UserID, Valid: true}
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO activity (at, user_id, actor, action, subject, instance)
		VALUES (?, ?, ?, ?, ?, ?)`,
		e.At.Unix(), user, e.Actor, string(e.Action), e.Subject, e.Instance)
	return fkErr(err)
}

// Activity returns up to limit entries of the activity log, newest first:
// the newest of all for before 0, else those older than the entry with
// ID before.
func (s *Store) Activity(ctx context.Context, before int64, limit int) ([]activity.Entry, error) {
	q := `SELECT id, at, user_id, actor, action, subject, instance FROM activity`
	args := []any{}
	if before > 0 {
		q += ` WHERE id < ?`
		args = append(args, before)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []activity.Entry{}
	for rows.Next() {
		var e activity.Entry
		var at int64
		var user sql.NullInt64
		var action string
		if err := rows.Scan(&e.ID, &at, &user, &e.Actor, &action, &e.Subject, &e.Instance); err != nil {
			return nil, err
		}
		e.At = time.Unix(at, 0).UTC()
		e.UserID = user.Int64
		e.Action = activity.Action(action)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ErrRetentionOutOfRange is returned for an activity log retention
// outside activity.MinRetentionDays to activity.MaxRetentionDays.
var ErrRetentionOutOfRange = fmt.Errorf("store: the activity log keeps entries %d to %d days",
	activity.MinRetentionDays, activity.MaxRetentionDays)

// activityRetentionKey is the Host setting that holds how many days the
// activity log keeps entries.
const activityRetentionKey = "activity_retention_days"

// ActivityRetention returns how many days the activity log keeps
// entries: the Host setting, or activity.DefaultRetentionDays.
func (s *Store) ActivityRetention(ctx context.Context) (int, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, activityRetentionKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return activity.DefaultRetentionDays, nil
	}
	if err != nil {
		return 0, err
	}
	var days int
	if err := json.Unmarshal([]byte(raw), &days); err != nil {
		return 0, fmt.Errorf("read %s: %w", activityRetentionKey, err)
	}
	return days, nil
}

// SetActivityRetention sets how many days the activity log keeps entries,
// or returns ErrRetentionOutOfRange. Older entries go at the next
// PruneActivity.
func (s *Store) SetActivityRetention(ctx context.Context, days int) error {
	if days < activity.MinRetentionDays || days > activity.MaxRetentionDays {
		return ErrRetentionOutOfRange
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		activityRetentionKey, strconv.Itoa(days))
	return err
}

// PruneActivity deletes the activity log's entries that are older at now
// than its retention.
func (s *Store) PruneActivity(ctx context.Context, now time.Time) error {
	days, err := s.ActivityRetention(ctx)
	if err != nil {
		return err
	}
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	_, err = s.db.ExecContext(ctx, `DELETE FROM activity WHERE at < ?`, cutoff.Unix())
	return err
}
