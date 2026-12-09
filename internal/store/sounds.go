package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Sound is a short clip for the soundboard, played over the music (PRD
// 5.1). Sounds are uploaded, or imported from SinusBot SFX Tracks.
type Sound struct {
	ID   int64
	Name string
	// Blob is the SHA-256 of its audio, its name in the blob store, which
	// Tracks may share.
	Blob     string
	Duration time.Duration
	// Volume is its own volume in percent, 1 to 100; 0 plays it at the
	// default.
	Volume int
	// AddedBy is the User who added it, 0 if that User is gone, and
	// AddedByName their username.
	AddedBy     int64
	AddedByName string
	CreatedAt   time.Time
}

const selectSounds = `SELECT s.id, s.name, s.blob, s.duration_ms, ifnull(s.volume, 0), ifnull(s.added_by, 0),
	ifnull(u.username, ''), s.created_at
	FROM sounds s LEFT JOIN users u ON u.id = s.added_by`

func scanSound(row interface{ Scan(...any) error }) (Sound, error) {
	var s Sound
	var ms, created int64
	err := row.Scan(&s.ID, &s.Name, &s.Blob, &ms, &s.Volume, &s.AddedBy, &s.AddedByName, &created)
	s.Duration, s.CreatedAt = time.Duration(ms)*time.Millisecond, time.Unix(created, 0)
	return s, err
}

// Sounds returns every Sound, by name.
func (s *Store) Sounds(ctx context.Context) ([]Sound, error) {
	rows, err := s.db.QueryContext(ctx, selectSounds+` ORDER BY s.name COLLATE NOCASE, s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Sound{}
	for rows.Next() {
		so, err := scanSound(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, so)
	}
	return out, rows.Err()
}

// Sound returns the Sound with that ID.
func (s *Store) Sound(ctx context.Context, id int64) (Sound, error) {
	so, err := scanSound(s.db.QueryRowContext(ctx, selectSounds+` WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Sound{}, ErrNotFound
	}
	return so, err
}

// CreateSound adds a Sound on blob, at the default volume, added by the
// User addedBy at now.
func (s *Store) CreateSound(ctx context.Context, blob, name string, duration time.Duration, addedBy int64, now time.Time) (Sound, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO sounds (name, blob, duration_ms, added_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		name, blob, duration.Milliseconds(), addedBy, now.Unix())
	if err != nil {
		return Sound{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Sound{}, err
	}
	s.soundsChanged()
	return s.Sound(ctx, id)
}

// EditSound renames the Sound with that ID and sets its own volume, 1 to
// 100, or 0 for the default. A Sound that doesn't exist is ErrNotFound.
func (s *Store) EditSound(ctx context.Context, id int64, name string, volume int) error {
	res, err := s.db.ExecContext(ctx, `UPDATE sounds SET name = ?, volume = ? WHERE id = ?`, name, nullVolume(volume), id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	s.soundsChanged()
	return nil
}

// DeleteSound deletes the Sound with that ID and returns it, and whether
// its blob is now unused by any Track or Sound, so the caller may remove
// it. A Sound that doesn't exist is ErrNotFound.
func (s *Store) DeleteSound(ctx context.Context, id int64) (so Sound, blobUnused bool, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		so, err = scanSound(tx.QueryRowContext(ctx, selectSounds+` WHERE s.id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sounds WHERE id = ?`, id); err != nil {
			return err
		}
		var used bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tracks WHERE blob = ?1) OR EXISTS (SELECT 1 FROM sounds WHERE blob = ?1)`,
			so.Blob).Scan(&used); err != nil {
			return err
		}
		blobUnused = !used
		return nil
	})
	if err != nil {
		return Sound{}, false, err
	}
	s.soundsChanged()
	return so, blobUnused, nil
}

// DefaultSoundMaxLength is the longest Sound an upload may add until an
// Owner sets another maximum (PRD 5.1).
const DefaultSoundMaxLength = 15 * time.Second

// Bounds of the maximum Sound length.
const (
	MinSoundMaxLength = time.Second
	MaxSoundMaxLength = time.Minute
)

// DefaultSoundCooldown is how long a User waits between Sounds until an
// Owner sets another cooldown (PRD 5.1).
const DefaultSoundCooldown = 3 * time.Second

// MaxSoundCooldown is the longest Sound cooldown; 0 turns it off.
const MaxSoundCooldown = time.Minute

// SoundboardSettings are the soundboard's Host settings.
type SoundboardSettings struct {
	// MaxLength is the longest Sound an upload may add.
	MaxLength time.Duration
	// Cooldown is how long a User waits after starting a Sound before
	// they may start another, on any Instance.
	Cooldown time.Duration
}

// ErrBadSoundboardSettings refuses a maximum Sound length outside
// MinSoundMaxLength to MaxSoundMaxLength or a cooldown outside 0 to
// MaxSoundCooldown, or either not in whole seconds.
var ErrBadSoundboardSettings = fmt.Errorf("the maximum Sound length must be %d to %d s and the cooldown 0 to %d s, in whole seconds",
	int(MinSoundMaxLength/time.Second), int(MaxSoundMaxLength/time.Second), int(MaxSoundCooldown/time.Second))

// SoundMaxLength returns the longest Sound an upload may add. It bounds
// uploads only: Sounds already there play whatever their length.
func (s *Store) SoundMaxLength(ctx context.Context) (time.Duration, error) {
	return s.seconds(ctx, SettingSoundMaxLength, DefaultSoundMaxLength)
}

// SoundCooldown returns how long a User waits after starting a Sound
// before they may start another.
func (s *Store) SoundCooldown(ctx context.Context) (time.Duration, error) {
	return s.seconds(ctx, SettingSoundCooldown, DefaultSoundCooldown)
}

// seconds returns the Host setting key, saved in whole seconds, or def
// if it was never saved.
func (s *Store) seconds(ctx context.Context, key SettingKey, def time.Duration) (time.Duration, error) {
	secs := int(def / time.Second)
	if _, err := s.Setting(ctx, key, &secs); err != nil {
		return 0, err
	}
	return time.Duration(secs) * time.Second, nil
}

// SetSoundboardSettings saves the soundboard's settings, both or
// neither, or returns ErrBadSoundboardSettings.
func (s *Store) SetSoundboardSettings(ctx context.Context, v SoundboardSettings) error {
	if v.MaxLength < MinSoundMaxLength || v.MaxLength > MaxSoundMaxLength || v.MaxLength%time.Second != 0 ||
		v.Cooldown < 0 || v.Cooldown > MaxSoundCooldown || v.Cooldown%time.Second != 0 {
		return ErrBadSoundboardSettings
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := setSetting(ctx, tx, SettingSoundMaxLength, int(v.MaxLength/time.Second)); err != nil {
			return err
		}
		return setSetting(ctx, tx, SettingSoundCooldown, int(v.Cooldown/time.Second))
	})
}
