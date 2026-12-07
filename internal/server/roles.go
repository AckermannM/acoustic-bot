package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// permissionInfo is one Permission of the catalogue.
type permissionInfo struct {
	Name access.Permission `json:"name"`
	// InstanceLevel is whether an Instance-scoped Grant confers it.
	InstanceLevel bool `json:"instanceLevel"`
}

func (a *api) listPermissions(w http.ResponseWriter, _ *http.Request, _ *caller) {
	out := []permissionInfo{}
	for _, p := range access.Catalogue() {
		out = append(out, permissionInfo{Name: p, InstanceLevel: access.InstanceLevel(p)})
	}
	writeJSON(w, http.StatusOK, out)
}

type roleInfo struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Shipped Roles can be edited but not deleted.
	Shipped     bool                `json:"shipped"`
	Permissions []access.Permission `json:"permissions"`
}

func newRoleInfo(r access.Role) roleInfo {
	return roleInfo{ID: r.ID, Name: r.Name, Shipped: r.Shipped != "", Permissions: r.Permissions}
}

func (a *api) listRoles(w http.ResponseWriter, r *http.Request, _ *caller) {
	all, err := a.o.Store.Roles(r.Context())
	if err != nil {
		internalError(w, r, "list Roles", err)
		return
	}
	out := make([]roleInfo, 0, len(all))
	for _, ro := range all {
		out = append(out, newRoleInfo(ro))
	}
	writeJSON(w, http.StatusOK, out)
}

type roleEdit struct {
	Name        string              `json:"name"`
	Permissions []access.Permission `json:"permissions"`
}

// readRoleEdit reads and checks a Role's name and Permissions, or answers
// 400.
func readRoleEdit(w http.ResponseWriter, r *http.Request) (roleEdit, bool) {
	var e roleEdit
	if !readJSON(w, r, &e, "Send a JSON object with name and permissions.") {
		return e, false
	}
	e.Name = strings.TrimSpace(e.Name)
	if e.Name == "" || utf8.RuneCountInString(e.Name) > 64 {
		writeError(w, http.StatusBadRequest, "A Role's name is 1 to 64 characters.")
		return e, false
	}
	for _, p := range e.Permissions {
		if !access.Valid(p) {
			writeError(w, http.StatusBadRequest, "There is no Permission "+strconv.Quote(string(p))+".")
			return e, false
		}
	}
	return e, true
}

func (a *api) createRole(w http.ResponseWriter, r *http.Request, c *caller) {
	e, ok := readRoleEdit(w, r)
	if !ok {
		return
	}
	ro, err := a.o.Store.CreateRole(r.Context(), e.Name, e.Permissions, time.Now())
	if !roleChanged(w, r, "save Role", err) {
		return
	}
	slog.InfoContext(r.Context(), "Role created", "role_id", ro.ID, "by", c.user.ID)
	writeJSON(w, http.StatusCreated, newRoleInfo(ro))
}

func (a *api) editRole(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "No such Role.")
	if !ok {
		return
	}
	e, ok := readRoleEdit(w, r)
	if !ok {
		return
	}
	ro, err := a.o.Store.UpdateRole(r.Context(), id, e.Name, e.Permissions)
	if !roleChanged(w, r, "save Role", err) {
		return
	}
	slog.InfoContext(r.Context(), "Role edited", "role_id", ro.ID, "by", c.user.ID)
	writeJSON(w, http.StatusOK, newRoleInfo(ro))
}

func (a *api) deleteRole(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "No such Role.")
	if !ok {
		return
	}
	err := a.o.Store.DeleteRole(r.Context(), id)
	if errors.Is(err, store.ErrShippedRole) {
		writeError(w, http.StatusConflict, "A shipped Role can be edited but not deleted.")
		return
	}
	if !roleChanged(w, r, "delete Role", err) {
		return
	}
	slog.InfoContext(r.Context(), "Role deleted", "role_id", id, "by", c.user.ID)
	w.WriteHeader(http.StatusNoContent)
}

// roleChanged reports whether a change to a Role succeeded, and otherwise
// answers for err.
func roleChanged(w http.ResponseWriter, r *http.Request, what string, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrRoleNameTaken):
		writeError(w, http.StatusConflict, "Another Role has that name.")
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "No such Role.")
	default:
		internalError(w, r, what, err)
	}
	return false
}

// grantInfo is a Grant as the API shows it. InstanceID is null for a
// Host-wide Grant.
type grantInfo struct {
	ID         int64       `json:"id"`
	RoleID     int64       `json:"roleId"`
	Subject    subjectInfo `json:"subject"`
	InstanceID *int64      `json:"instanceId"`
}

type subjectInfo struct {
	Kind        access.SubjectKind `json:"kind"`
	UserID      int64              `json:"userId,omitempty"`
	VoiceServer string             `json:"voiceServer,omitempty"`
	ServerGroup int64              `json:"serverGroup,omitempty"`
}

// grantEdit is a request body for creating a Grant.
type grantEdit struct {
	RoleID     int64       `json:"roleId"`
	Subject    subjectInfo `json:"subject"`
	InstanceID *int64      `json:"instanceId"`
}

func newGrantInfo(g access.Grant) grantInfo {
	out := grantInfo{
		ID:     g.ID,
		RoleID: g.Role,
		Subject: subjectInfo{
			Kind:        g.Subject.Kind,
			UserID:      g.Subject.User,
			VoiceServer: g.Subject.VoiceServer,
			ServerGroup: g.Subject.ServerGroup,
		},
	}
	if g.Instance != 0 {
		out.InstanceID = &g.Instance
	}
	return out
}

func (a *api) listGrants(w http.ResponseWriter, r *http.Request, _ *caller) {
	all, err := a.o.Store.Grants(r.Context())
	if err != nil {
		internalError(w, r, "list Grants", err)
		return
	}
	out := make([]grantInfo, 0, len(all))
	for _, g := range all {
		out = append(out, newGrantInfo(g))
	}
	writeJSON(w, http.StatusOK, out)
}

// createGrant saves a Grant. A server-group Grant names its Voice server,
// and when it is for one Instance, that Instance's Voice server.
func (a *api) createGrant(w http.ResponseWriter, r *http.Request, c *caller) {
	var body grantEdit
	if !readJSON(w, r, &body, "Send a JSON object with roleId, subject and instanceId.") {
		return
	}
	g := access.Grant{
		Role: body.RoleID,
		Subject: access.Subject{
			Kind:        body.Subject.Kind,
			User:        body.Subject.UserID,
			VoiceServer: strings.TrimSpace(body.Subject.VoiceServer),
			ServerGroup: body.Subject.ServerGroup,
		},
	}
	if body.InstanceID != nil {
		g.Instance = *body.InstanceID
	}
	switch g.Subject.Kind {
	case access.SubjectUser, access.SubjectGuests:
	case access.SubjectServerGroup:
		if g.Subject.VoiceServer == "" {
			writeError(w, http.StatusBadRequest, "A server-group Grant names its Voice server.")
			return
		}
		if g.Subject.ServerGroup <= 0 {
			writeError(w, http.StatusBadRequest, "A server group's ID is a positive number.")
			return
		}
		if g.Instance != 0 {
			in, err := a.o.Store.Instance(r.Context(), g.Instance)
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, http.StatusBadRequest, "No such Instance.")
				return
			}
			if err != nil {
				internalError(w, r, "look up Instance", err)
				return
			}
			if !access.SameVoiceServer(g.Subject.VoiceServer, in.Settings.ServerAddress) {
				writeError(w, http.StatusBadRequest, "The Instance connects to another Voice server, "+in.Settings.ServerAddress+".")
				return
			}
		}
	default:
		writeError(w, http.StatusBadRequest, `A Grant's subject is a "user", a "serverGroup" or the "guests".`)
		return
	}
	g, err := a.o.Store.CreateGrant(r.Context(), g, time.Now())
	switch {
	case errors.Is(err, store.ErrGrantExists):
		writeError(w, http.StatusConflict, "That Grant exists.")
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusBadRequest, "The Role, User or Instance doesn't exist.")
		return
	case err != nil:
		internalError(w, r, "create Grant", err)
		return
	}
	slog.InfoContext(r.Context(), "Grant created", "grant_id", g.ID, "role_id", g.Role, "by", c.user.ID)
	writeJSON(w, http.StatusCreated, newGrantInfo(g))
}

func (a *api) deleteGrant(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "No such Grant.")
	if !ok {
		return
	}
	err := a.o.Store.DeleteGrant(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Grant.")
		return
	}
	if err != nil {
		internalError(w, r, "delete Grant", err)
		return
	}
	slog.InfoContext(r.Context(), "Grant deleted", "grant_id", id, "by", c.user.ID)
	w.WriteHeader(http.StatusNoContent)
}

// pathID returns the path's {id}, or answers 404 with notFound.
func pathID(w http.ResponseWriter, r *http.Request, notFound string) (int64, bool) {
	return pathInt(w, r, "id", notFound)
}

// pathInt returns the path's integer wildcard name, or answers 404 with
// notFound.
func pathInt(w http.ResponseWriter, r *http.Request, name, notFound string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, notFound)
		return 0, false
	}
	return id, true
}
