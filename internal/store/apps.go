package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
)

// AppTokenPrefix starts every Companion App token, so that one is
// recognised when it leaks, in a log or a repository.
const AppTokenPrefix = "acb_"

// appUseStep is how far apart two recorded uses of a grant are at least.
const appUseStep = time.Minute

// AppKind is how a Companion App was authorised.
type AppKind string

// The ways to authorise a Companion App.
const (
	// AppPaired is an app paired through the device-code flow.
	AppPaired AppKind = "paired"
	// AppPersonal is a personal token a User created.
	AppPersonal AppKind = "personal"
)

// AppGrant is a Companion App grant: what a User authorised one app to do
// for them.
type AppGrant struct {
	ID int64
	// User is the User it acts for.
	User int64
	Name string
	Kind AppKind
	// Scopes are what it may call, in the PRD's order.
	Scopes []access.Scope
	// AllInstances is true for a grant that works on every Instance;
	// otherwise it works only on Instances, which may be none once they
	// are deleted.
	AllInstances bool
	Instances    []int64
	CreatedAt    time.Time
	// LastUsed is when its token was last used, to the minute; zero if
	// never.
	LastUsed time.Time
}

// Covers reports whether g works on the Instance id.
func (g AppGrant) Covers(id int64) bool {
	return g.AllInstances || slices.Contains(g.Instances, id)
}

// HasScope reports whether g holds the Scope s.
func (g AppGrant) HasScope(s access.Scope) bool {
	return slices.Contains(g.Scopes, s)
}

// CreateAppGrant authorises a Companion App for g.User, with g's name,
// kind, Scopes and Instances (none for all), and returns the grant with
// its token. The token is shown once: only its hash is stored. An unknown
// User or Instance gives ErrNotFound.
func (s *Store) CreateAppGrant(ctx context.Context, g AppGrant, now time.Time) (AppGrant, string, error) {
	token := AppTokenPrefix + newToken()
	var out AppGrant
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var id int64
		err := tx.QueryRowContext(ctx, `
			INSERT INTO app_grants (user_id, name, kind, scopes, all_instances, token_hash, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			g.User, g.Name, g.Kind, joinScopes(g.Scopes), len(g.Instances) == 0, tokenHash(token), now.Unix()).Scan(&id)
		if err != nil {
			return fkErr(err)
		}
		for _, in := range g.Instances {
			if _, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO app_grant_instances (grant_id, instance_id) VALUES (?, ?)`, id, in); err != nil {
				return fkErr(err)
			}
		}
		out, err = appGrant(ctx, tx, appGrantSelect+` WHERE g.id = ?`, id)
		return err
	})
	if err != nil {
		return AppGrant{}, "", err
	}
	return out, token, nil
}

// AppGrants returns the User's Companion App grants, oldest first.
func (s *Store) AppGrants(ctx context.Context, userID int64) ([]AppGrant, error) {
	rows, err := s.db.QueryContext(ctx, appGrantSelect+` WHERE g.user_id = ? ORDER BY g.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AppGrant{}
	for rows.Next() {
		g, err := scanAppGrant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Instances, err = appGrantInstances(ctx, s.db, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AppGrantByToken returns the grant whose token is token, with its User,
// and records its use at now, at most once a minute. A token that is
// unknown or was revoked gives ErrNotFound, as does one whose User is
// gone.
func (s *Store) AppGrantByToken(ctx context.Context, token string, now time.Time) (AppGrant, User, error) {
	var g AppGrant
	var u User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		g, err = appGrant(ctx, tx, appGrantSelect+` WHERE g.token_hash = ?`, tokenHash(token))
		if err != nil {
			return err
		}
		if u, err = scanUser(tx.QueryRowContext(ctx, `
			SELECT id, username, password_hash, owner, created_at FROM users WHERE id = ?`, g.User)); err != nil {
			return err
		}
		if !g.LastUsed.IsZero() && now.Sub(g.LastUsed) < appUseStep {
			return nil
		}
		g.LastUsed = time.Unix(now.Unix(), 0)
		_, err = tx.ExecContext(ctx, `UPDATE app_grants SET last_used_at = ? WHERE id = ?`, now.Unix(), g.ID)
		return err
	})
	if err != nil {
		return AppGrant{}, User{}, err
	}
	return g, u, nil
}

// DeleteAppGrant revokes the User's grant id and returns it. A grant that
// doesn't exist or is someone else's gives ErrNotFound.
func (s *Store) DeleteAppGrant(ctx context.Context, userID, id int64) (AppGrant, error) {
	var g AppGrant
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		g, err = appGrant(ctx, tx, appGrantSelect+` WHERE g.id = ? AND g.user_id = ?`, id, userID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM app_grants WHERE id = ?`, id)
		return err
	})
	return g, err
}

const appGrantSelect = `
	SELECT g.id, g.user_id, g.name, g.kind, g.scopes, g.all_instances, g.created_at, g.last_used_at
	FROM app_grants g`

// appGrant returns the one grant query selects, with its Instances.
func appGrant(ctx context.Context, tx *sql.Tx, query string, args ...any) (AppGrant, error) {
	g, err := scanAppGrant(tx.QueryRowContext(ctx, query, args...))
	if err != nil {
		return AppGrant{}, err
	}
	g.Instances, err = appGrantInstances(ctx, tx, g.ID)
	return g, err
}

func appGrantInstances(ctx context.Context, q queryer, id int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT instance_id FROM app_grant_instances WHERE grant_id = ? ORDER BY instance_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var in int64
		if err := rows.Scan(&in); err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

func scanAppGrant(row interface{ Scan(...any) error }) (AppGrant, error) {
	var g AppGrant
	var scopes string
	var created int64
	var used sql.NullInt64
	err := row.Scan(&g.ID, &g.User, &g.Name, &g.Kind, &scopes, &g.AllInstances, &created, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return AppGrant{}, ErrNotFound
	}
	if err != nil {
		return AppGrant{}, err
	}
	for _, sc := range strings.Fields(scopes) {
		g.Scopes = append(g.Scopes, access.Scope(sc))
	}
	g.Scopes = access.OrderedScopes(g.Scopes)
	g.CreatedAt = time.Unix(created, 0)
	if used.Valid {
		g.LastUsed = time.Unix(used.Int64, 0)
	}
	return g, nil
}

func joinScopes(ss []access.Scope) string {
	names := []string{}
	for _, s := range access.OrderedScopes(ss) {
		names = append(names, string(s))
	}
	return strings.Join(names, " ")
}
