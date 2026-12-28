package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrVoiceIdentityTaken is returned when linking by hand a Voice identity
// that another User has.
var ErrVoiceIdentityTaken = errors.New("store: the Voice identity is linked to another User")

// VoiceIdentity is a User's identity on a Voice platform, such as a
// TeamSpeak UID, linked so the bot recognises them in voice-server chat.
type VoiceIdentity struct {
	ID   int64
	User int64
	voice.IdentityKey
	CreatedAt time.Time
}

// LinkCodeLifetime is how long a link code works.
const LinkCodeLifetime = 15 * time.Minute

// linkCodeAlphabet is Crockford's base32: no I, L, O or U, so a code read
// off the screen is typed right.
const linkCodeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// linkCodeLen is the number of characters in a link code, shown as two
// groups of four. 32^8 codes: guessing one in the lifetime of a code, at
// the rate chat allows, isn't practical.
const linkCodeLen = 8

// CreateLinkCode issues a link code for the User, in place of any earlier
// one, and returns it with when it expires. Only its hash is stored.
func (s *Store) CreateLinkCode(ctx context.Context, userID int64, now time.Time) (string, time.Time, error) {
	raw := make([]byte, linkCodeLen)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	var b strings.Builder
	for i, c := range raw {
		if i == linkCodeLen/2 {
			b.WriteByte('-')
		}
		b.WriteByte(linkCodeAlphabet[int(c)%len(linkCodeAlphabet)])
	}
	code := b.String()
	expires := time.Unix(now.Add(LinkCodeLifetime).Unix(), 0)
	if _, err := s.db.ExecContext(ctx, `DELETE FROM link_codes WHERE expires_at <= ?`, now.Unix()); err != nil {
		return "", time.Time{}, err
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO link_codes (code_hash, user_id, expires_at) VALUES (?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET code_hash = excluded.code_hash, expires_at = excluded.expires_at`,
		linkCodeHash(code), userID, expires.Unix())
	if err != nil {
		return "", time.Time{}, fkErr(err)
	}
	return code, expires, nil
}

// RedeemLinkCode uses up a link code and links k to its User, moving k
// from another User if need be: whoever sends the code holds both the code
// and the identity. It returns the User, or ErrNotFound for a code that is
// wrong, used or expired, and for an invalid k, which leaves the code. Case, spaces and dashes in code don't matter.
func (s *Store) RedeemLinkCode(ctx context.Context, code string, k voice.IdentityKey, now time.Time) (User, error) {
	code = normaliseLinkCode(code)
	if len(code) != linkCodeLen || !k.Valid() {
		return User{}, ErrNotFound
	}
	var u User
	// changed are the Users who gained or lost k: none if it was the
	// User's already.
	var changed []int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var userID int64
		err := tx.QueryRowContext(ctx, `
			DELETE FROM link_codes WHERE code_hash = ? AND expires_at > ? RETURNING user_id`,
			linkCodeHash(code), now.Unix()).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var previous int64
		err = tx.QueryRowContext(ctx, `SELECT user_id FROM voice_identities WHERE `+isIdentity, identityArgs(k)...).Scan(&previous)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			changed = []int64{userID}
		case err != nil:
			return err
		case previous != userID:
			changed = []int64{userID, previous}
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO voice_identities (user_id, voice_platform, installation, uid, created_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (voice_platform, installation, uid) DO UPDATE SET user_id = excluded.user_id, created_at = excluded.created_at
			WHERE user_id <> excluded.user_id`,
			userID, k.Platform, k.Installation, k.UID, now.Unix()); err != nil {
			return err
		}
		u, err = scanUser(tx.QueryRowContext(ctx, `
			SELECT id, username, password_hash, owner, created_at FROM users WHERE id = ?`, userID))
		return err
	})
	if err != nil {
		return User{}, err
	}
	s.voiceIdentitiesChanged(changed...)
	return u, nil
}

// normaliseLinkCode upper-cases code and drops what people type between
// its groups.
func normaliseLinkCode(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToUpper(strings.TrimSpace(code)))
}

func linkCodeHash(code string) []byte {
	h := sha256.Sum256([]byte(normaliseLinkCode(code)))
	return h[:]
}

// LinkVoiceIdentity links k, which must be valid, to the User by hand. It
// returns ErrVoiceIdentityTaken if another User has k, and ErrNotFound for an
// unknown User. Linking a User's own identity again changes nothing.
func (s *Store) LinkVoiceIdentity(ctx context.Context, userID int64, k voice.IdentityKey, now time.Time) (VoiceIdentity, error) {
	if !k.Valid() {
		return VoiceIdentity{}, errors.New("store: not a Voice identity that can be linked")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO voice_identities (user_id, voice_platform, installation, uid, created_at) VALUES (?, ?, ?, ?, ?)`,
		userID, k.Platform, k.Installation, k.UID, now.Unix())
	if isUnique(err) {
		vi, err := s.voiceIdentity(ctx, k)
		if err == nil && vi.User != userID {
			return VoiceIdentity{}, ErrVoiceIdentityTaken
		}
		return vi, err
	}
	if err != nil {
		return VoiceIdentity{}, fkErr(err)
	}
	s.voiceIdentitiesChanged(userID)
	return s.voiceIdentity(ctx, k)
}

// UnlinkVoiceIdentity removes the User's Voice identity with that ID, or
// returns ErrNotFound if the User has none such.
func (s *Store) UnlinkVoiceIdentity(ctx context.Context, userID, id int64) error {
	err := deleteOne(ctx, s.db, `DELETE FROM voice_identities WHERE id = ? AND user_id = ?`, id, userID)
	if err == nil {
		s.voiceIdentitiesChanged(userID)
	}
	return err
}

// UserByVoiceIdentity returns the User k is linked to, or ErrNotFound.
func (s *Store) UserByVoiceIdentity(ctx context.Context, k voice.IdentityKey) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `
		SELECT u.id, u.username, u.password_hash, u.owner, u.created_at
		FROM voice_identities v JOIN users u ON u.id = v.user_id
		WHERE `+isIdentity, identityArgs(k)...))
}

// UserVoiceIdentities returns the User's Voice identities, oldest first.
func (s *Store) UserVoiceIdentities(ctx context.Context, userID int64) ([]VoiceIdentity, error) {
	return s.voiceIdentities(ctx, `WHERE user_id = ?`, userID)
}

// VoiceIdentities returns every User's Voice identities, oldest first.
func (s *Store) VoiceIdentities(ctx context.Context) ([]VoiceIdentity, error) {
	return s.voiceIdentities(ctx, ``)
}

// isIdentity is the condition for the Voice identity whose identityArgs are
// its arguments. It is the only way to look one up: all three belong to it.
const isIdentity = `voice_platform = ? AND installation = ? AND uid = ?`

func identityArgs(k voice.IdentityKey) []any { return []any{k.Platform, k.Installation, k.UID} }

func (s *Store) voiceIdentity(ctx context.Context, k voice.IdentityKey) (VoiceIdentity, error) {
	vs, err := s.voiceIdentities(ctx, `WHERE `+isIdentity, identityArgs(k)...)
	if err != nil {
		return VoiceIdentity{}, err
	}
	if len(vs) == 0 {
		return VoiceIdentity{}, ErrNotFound
	}
	return vs[0], nil
}

func (s *Store) voiceIdentities(ctx context.Context, where string, args ...any) ([]VoiceIdentity, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, voice_platform, installation, uid, created_at FROM voice_identities `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VoiceIdentity{}
	for rows.Next() {
		var v VoiceIdentity
		var created int64
		if err := rows.Scan(&v.ID, &v.User, &v.Platform, &v.Installation, &v.UID, &created); err != nil {
			return nil, err
		}
		v.CreatedAt = time.Unix(created, 0)
		out = append(out, v)
	}
	return out, rows.Err()
}

// fkErr turns a foreign-key violation, a row referred to that doesn't
// exist (such as a User or folder), into ErrNotFound.
func fkErr(err error) error {
	if isForeignKey(err) {
		return ErrNotFound
	}
	return err
}

// isForeignKey reports whether err is a foreign-key violation.
func isForeignKey(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY
}
