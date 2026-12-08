package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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
	// SettingYtDlp holds yt-dlp's update settings.
	SettingYtDlp SettingKey = "ytdlp.settings"
	// SettingYtDlpLast holds the last yt-dlp update's result.
	SettingYtDlpLast SettingKey = "ytdlp.last"
)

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
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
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
