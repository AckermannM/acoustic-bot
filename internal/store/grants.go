package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// ErrGrantExists is returned when the same Grant is saved twice.
var ErrGrantExists = errors.New("store: the Grant exists")

// ErrNoVoiceServer is returned for a server-group Grant that names no
// Voice server.
var ErrNoVoiceServer = errors.New("store: a server-group Grant names its Voice server")

// Grants returns every Grant, oldest first.
func (s *Store) Grants(ctx context.Context) ([]access.Grant, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, role_id, user_id, voice_platform, voice_server, server_group, guests, instance_id
		FROM grants ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []access.Grant{}
	for rows.Next() {
		var g access.Grant
		var user, group, instance sql.NullInt64
		var platform, server sql.NullString
		var guests bool
		if err := rows.Scan(&g.ID, &g.Role, &user, &platform, &server, &group, &guests, &instance); err != nil {
			return nil, err
		}
		switch {
		case user.Valid:
			g.Subject = access.Subject{Kind: access.SubjectUser, User: user.Int64}
		case group.Valid:
			g.Subject = access.Subject{Kind: access.SubjectServerGroup, Platform: voice.PlatformID(platform.String), VoiceServer: server.String, ServerGroup: group.Int64}
		case guests:
			g.Subject = access.Subject{Kind: access.SubjectGuests}
		}
		g.Instance = instance.Int64
		out = append(out, g)
	}
	return out, rows.Err()
}

// CreateGrant saves g, whose ID is ignored. A server-group Grant is always
// for TeamSpeak 3, the only Voice platform with server groups, and its Voice
// server is saved normalised. It returns ErrNotFound if the Role, User or
// Instance doesn't exist, and ErrGrantExists if the same Grant does.
func (s *Store) CreateGrant(ctx context.Context, g access.Grant, now time.Time) (access.Grant, error) {
	var user, group, instance sql.NullInt64
	var platform, server sql.NullString
	guests := false
	switch g.Subject.Kind {
	case access.SubjectUser:
		g.Subject = access.Subject{Kind: g.Subject.Kind, User: g.Subject.User}
		user = sql.NullInt64{Int64: g.Subject.User, Valid: true}
	case access.SubjectServerGroup:
		g.Subject.User = 0
		g.Subject.Platform = voice.TeamSpeak3
		g.Subject.VoiceServer = g.Subject.Platform.NormaliseAddress(g.Subject.VoiceServer)
		if g.Subject.VoiceServer == "" {
			return access.Grant{}, ErrNoVoiceServer
		}
		platform = sql.NullString{String: string(g.Subject.Platform), Valid: true}
		server = sql.NullString{String: g.Subject.VoiceServer, Valid: true}
		group = sql.NullInt64{Int64: g.Subject.ServerGroup, Valid: true}
	case access.SubjectGuests:
		g.Subject = access.Subject{Kind: g.Subject.Kind}
		guests = true
	default:
		return access.Grant{}, fmt.Errorf("store: unknown Grant subject %q", g.Subject.Kind)
	}
	if g.Instance != 0 {
		instance = sql.NullInt64{Int64: g.Instance, Valid: true}
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO grants (role_id, user_id, voice_platform, voice_server, server_group, guests, instance_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		g.Role, user, platform, server, group, guests, instance, now.Unix())
	switch {
	case isUnique(err):
		return access.Grant{}, ErrGrantExists
	case err != nil:
		return access.Grant{}, fkErr(err)
	}
	if g.ID, err = res.LastInsertId(); err != nil {
		return access.Grant{}, err
	}
	return g, nil
}

// DeleteGrant deletes the Grant with that ID.
func (s *Store) DeleteGrant(ctx context.Context, id int64) error {
	return deleteOne(ctx, s.db, `DELETE FROM grants WHERE id = ?`, id)
}

// Policy returns every Role and Grant, for deciding Permissions.
func (s *Store) Policy(ctx context.Context) (access.Policy, error) {
	roles, err := s.Roles(ctx)
	if err != nil {
		return access.Policy{}, err
	}
	grants, err := s.Grants(ctx)
	if err != nil {
		return access.Policy{}, err
	}
	return access.Policy{Roles: roles, Grants: grants}, nil
}

// deleteOne runs a DELETE meant to remove one row, returning ErrNotFound
// if it removed none.
func deleteOne(ctx context.Context, db *sql.DB, query string, args ...any) error {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}
