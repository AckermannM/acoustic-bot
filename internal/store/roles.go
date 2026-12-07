package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
)

// ErrShippedRole is returned when deleting one of the shipped Roles.
var ErrShippedRole = errors.New("store: shipped Roles can't be deleted")

// ErrRoleNameTaken is returned when another Role has the same name,
// ignoring case.
var ErrRoleNameTaken = errors.New("store: Role name taken")

// Roles returns every Role with its Permissions, oldest first.
func (s *Store) Roles(ctx context.Context) ([]access.Role, error) {
	return s.roles(ctx, `SELECT id, name, ifnull(shipped, '') FROM roles ORDER BY id`)
}

// Role returns the Role with that ID.
func (s *Store) Role(ctx context.Context, id int64) (access.Role, error) {
	rs, err := s.roles(ctx, `SELECT id, name, ifnull(shipped, '') FROM roles WHERE id = ?`, id)
	if err != nil {
		return access.Role{}, err
	}
	if len(rs) == 0 {
		return access.Role{}, ErrNotFound
	}
	return rs[0], nil
}

// roles runs query, which selects id, name and shipped, and adds each
// Role's Permissions.
func (s *Store) roles(ctx context.Context, query string, args ...any) ([]access.Role, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := []access.Role{}
	byID := map[int64]int{}
	for rows.Next() {
		var r access.Role
		if err := rows.Scan(&r.ID, &r.Name, &r.Shipped); err != nil {
			rows.Close()
			return nil, err
		}
		r.Permissions = []access.Permission{}
		byID[r.ID] = len(out)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	rows, err = s.db.QueryContext(ctx, `SELECT role_id, permission FROM role_permissions`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var p access.Permission
		if err := rows.Scan(&id, &p); err != nil {
			return nil, err
		}
		if i, ok := byID[id]; ok {
			out[i].Permissions = append(out[i].Permissions, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Permissions = access.Ordered(out[i].Permissions)
	}
	return out, nil
}

// CreateRole adds a custom Role.
func (s *Store) CreateRole(ctx context.Context, name string, perms []access.Permission, now time.Time) (access.Role, error) {
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO roles (name, created_at) VALUES (?, ?)`, name, now.Unix())
		if err != nil {
			return roleNameErr(err)
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		return setPermissions(ctx, tx, id, perms)
	})
	if err != nil {
		return access.Role{}, err
	}
	return s.Role(ctx, id)
}

// UpdateRole renames a Role and replaces its Permissions. Shipped Roles
// can be edited too.
func (s *Store) UpdateRole(ctx context.Context, id int64, name string, perms []access.Permission) (access.Role, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE roles SET name = ? WHERE id = ?`, name, id)
		if err != nil {
			return roleNameErr(err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = ?`, id); err != nil {
			return err
		}
		return setPermissions(ctx, tx, id, perms)
	})
	if err != nil {
		return access.Role{}, err
	}
	return s.Role(ctx, id)
}

// DeleteRole deletes a custom Role and its Grants. Shipped Roles are
// refused with ErrShippedRole.
func (s *Store) DeleteRole(ctx context.Context, id int64) error {
	err := deleteOne(ctx, s.db, `DELETE FROM roles WHERE id = ? AND shipped IS NULL`, id)
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	if _, err := s.Role(ctx, id); err != nil {
		return err
	}
	return ErrShippedRole
}

func setPermissions(ctx context.Context, tx *sql.Tx, role int64, perms []access.Permission) error {
	for _, p := range access.Ordered(perms) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO role_permissions (role_id, permission) VALUES (?, ?)`, role, p); err != nil {
			return err
		}
	}
	return nil
}

func roleNameErr(err error) error {
	if isUnique(err) {
		return ErrRoleNameTaken
	}
	return err
}

// inTx runs f in a transaction, committing if it returns nil.
func (s *Store) inTx(ctx context.Context, f func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := f(tx); err != nil {
		_ = tx.Rollback() // f's error is the one worth reporting
		return err
	}
	return tx.Commit()
}
