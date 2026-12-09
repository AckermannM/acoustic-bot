package server

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// userInfo is a User as the API shows it; never their password hash.
type userInfo struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	Owner     bool      `json:"owner"`
	CreatedAt time.Time `json:"createdAt"`
	// VoiceIdentities are the User's linked Voice identities.
	VoiceIdentities []voiceIdentityInfo `json:"voiceIdentities"`
}

func newUserInfo(u store.User) userInfo {
	return userInfo{ID: u.ID, Username: u.Username, Owner: u.Owner, CreatedAt: u.CreatedAt, VoiceIdentities: []voiceIdentityInfo{}}
}

func (a *api) listUsers(w http.ResponseWriter, r *http.Request, _ *caller) {
	all, err := a.o.Store.Users(r.Context())
	if err != nil {
		internalError(w, r, "list Users", err)
		return
	}
	vis, err := a.o.Store.VoiceIdentities(r.Context())
	if err != nil {
		internalError(w, r, "list Voice identities", err)
		return
	}
	byUser := map[int64][]voiceIdentityInfo{}
	for _, v := range vis {
		byUser[v.User] = append(byUser[v.User], newVoiceIdentityInfo(v))
	}
	out := make([]userInfo, 0, len(all))
	for _, u := range all {
		info := newUserInfo(u)
		if vs := byUser[u.ID]; vs != nil {
			info.VoiceIdentities = vs
		}
		out = append(out, info)
	}
	writeJSON(w, http.StatusOK, out)
}

// createUser adds a User who isn't an Owner and holds no Grants.
func (a *api) createUser(w http.ResponseWriter, r *http.Request, c *caller) {
	creds, ok := readCredentials(w, r)
	if !ok {
		return
	}
	hash, ok := newCredentials(w, r, creds)
	if !ok {
		return
	}
	u, err := a.o.Store.CreateUser(r.Context(), creds.Username, hash, time.Now())
	if errors.Is(err, store.ErrUsernameTaken) {
		writeError(w, http.StatusConflict, "Another User has that username.")
		return
	}
	if err != nil {
		internalError(w, r, "create User", err)
		return
	}
	slog.InfoContext(r.Context(), "User created", "user_id", u.ID, "by", c.user.ID)
	writeJSON(w, http.StatusCreated, newUserInfo(u))
}

type userEdit struct {
	Owner *bool `json:"owner"`
}

// editUser makes a User an Owner or not. Only an Owner may, since an
// Owner holds every Permission; the last Owner stays one.
func (a *api) editUser(w http.ResponseWriter, r *http.Request, c *caller) {
	u, ok := a.loadUser(w, r)
	if !ok {
		return
	}
	var e userEdit
	if !readJSON(w, r, &e, "Send a JSON object with owner.") {
		return
	}
	if e.Owner != nil && *e.Owner != u.Owner {
		if !c.user.Owner {
			writeError(w, http.StatusForbidden, "Only an Owner can make or unmake Owners.")
			return
		}
		if !userChanged(w, r, "set Owner", a.o.Store.SetOwner(r.Context(), u.ID, *e.Owner)) {
			return
		}
		u.Owner = *e.Owner
		slog.InfoContext(r.Context(), "Owner changed", "user_id", u.ID, "owner", u.Owner, "by", c.user.ID)
		action := activity.OwnerUnmade
		if u.Owner {
			action = activity.OwnerMade
		}
		a.record(r, c.user, action, u.Username, "")
	}
	writeJSON(w, http.StatusOK, newUserInfo(u))
}

// deleteUser deletes a User. Only an Owner may delete an Owner, and the
// last Owner stays.
func (a *api) deleteUser(w http.ResponseWriter, r *http.Request, c *caller) {
	u, ok := a.loadUser(w, r)
	if !ok {
		return
	}
	if u.Owner && !c.user.Owner {
		writeError(w, http.StatusForbidden, "Only an Owner can delete an Owner.")
		return
	}
	if !userChanged(w, r, "delete User", a.o.Store.DeleteUser(r.Context(), u.ID)) {
		return
	}
	slog.InfoContext(r.Context(), "User deleted", "user_id", u.ID, "by", c.user.ID)
	a.accessChanged.wake()
	w.WriteHeader(http.StatusNoContent)
}

// userChanged reports whether a change to a User succeeded, and otherwise
// answers for err: the last Owner, an unknown User, or an internal error.
func userChanged(w http.ResponseWriter, r *http.Request, what string, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrLastOwner):
		writeError(w, http.StatusConflict, "This is the last Owner. Make another User an Owner first.")
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "No such User.")
	default:
		internalError(w, r, what, err)
	}
	return false
}

// loadUser returns the User the path's {id} names, or answers 404.
func (a *api) loadUser(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	id, ok := pathID(w, r, "No such User.")
	if !ok {
		return store.User{}, false
	}
	u, err := a.o.Store.User(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such User.")
		return store.User{}, false
	}
	if err != nil {
		internalError(w, r, "look up User", err)
		return store.User{}, false
	}
	return u, true
}
