package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
)

// SettingKey names a Host setting. Every one is listed here, so they are
// found in one place and can't clash.
type SettingKey string

// The Host settings.
const (
	// SettingSMTP holds the SMTP settings an Owner saved.
	SettingSMTP SettingKey = "smtp"
	// SettingStreamCache holds the Stream cache's limits.
	SettingStreamCache SettingKey = "stream_cache"
	// SettingLinkPlaylistMax holds how many items of a playlist link are
	// saved.
	SettingLinkPlaylistMax SettingKey = "links.playlist_max"
	// SettingActivityRetention holds how many days the activity log keeps
	// entries.
	SettingActivityRetention SettingKey = "activity_retention_days"
	// SettingSoundMaxLength holds the longest Sound an upload may add, in
	// seconds.
	SettingSoundMaxLength SettingKey = "sounds.max_length_s"
	// SettingSoundCooldown holds how long a User waits between Sounds, in
	// seconds.
	SettingSoundCooldown SettingKey = "sounds.cooldown_s"
	// SettingYtDlp holds yt-dlp's update settings.
	SettingYtDlp SettingKey = "ytdlp.settings"
	// SettingYtDlpLast holds the last yt-dlp update's result.
	SettingYtDlpLast SettingKey = "ytdlp.last"
	// SettingFeatures holds the Feature switches saved in the web UI, as
	// an object of booleans by the switch's key.
	SettingFeatures SettingKey = "features"
)

// FeatureSwitch returns the saved choice for the Feature switch key: on
// unless it was turned off.
func (s *Store) FeatureSwitch(ctx context.Context, key string) (bool, error) {
	saved := map[string]bool{}
	if _, err := s.Setting(ctx, SettingFeatures, &saved); err != nil {
		return false, err
	}
	on, ok := saved[key]
	return on || !ok, nil
}

// SetFeatureSwitch saves the choice for the Feature switch key, leaving
// the other switches as they are.
func (s *Store) SetFeatureSwitch(ctx context.Context, key string, on bool) error {
	v := strconv.FormatBool(on)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES (?, json_object(?, json(?)))
		ON CONFLICT (key) DO UPDATE SET value = json_set(value, '$.' || json_quote(?), json(?))`,
		SettingFeatures, key, v, key, v)
	return err
}

// Setting reads the Host setting key into v, which it decodes from JSON.
// It reports false, leaving v alone, if the setting was never saved.
func (s *Store) Setting(ctx context.Context, key SettingKey, v any) (bool, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), v)
}

// SetSetting saves v, as JSON, as the Host setting key.
func (s *Store) SetSetting(ctx context.Context, key SettingKey, v any) error {
	return setSetting(ctx, s.db, key, v)
}

// setSetting is SetSetting through e, a database or a transaction.
func setSetting(ctx context.Context, e interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, key SettingKey, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = e.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, string(raw))
	return err
}

// DeleteSetting forgets the Host setting key. Forgetting one never saved
// is not an error.
func (s *Store) DeleteSetting(ctx context.Context, key SettingKey) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
	return err
}
