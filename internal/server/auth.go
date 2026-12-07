package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/password"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

const (
	sessionCookie   = "acoustic_session"
	sessionLifetime = 30 * 24 * time.Hour

	minPasswordLen = 8
	maxBodyBytes   = 4 << 10
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

// need is what an endpoint asks of its caller: nothing (public), a session,
// or a session whose User holds a Permission.
type need struct {
	signedIn bool
	perm     access.Permission
}

var (
	public   = need{}
	signedIn = need{signedIn: true}
)

func requires(p access.Permission) need { return need{signedIn: true, perm: p} }

func (n need) String() string {
	switch {
	case n.perm != "":
		return string(n.perm)
	case n.signedIn:
		return "signed-in"
	default:
		return "public"
	}
}

// caller is the signed-in User making a request.
type caller struct {
	user  store.User
	perms access.Set
}

type handler func(w http.ResponseWriter, r *http.Request, c *caller)

// route is one /api/v1 endpoint. Every route declares its need.
type route struct {
	pattern string
	need    need
	h       handler
}

// guard runs rt's handler only for a caller who meets its need. A refused
// request never reaches the handler, so it changes nothing.
func (a *api) guard(rt route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rt.need.signedIn {
			rt.h(w, r, nil)
			return
		}
		c, err := a.caller(r)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "Sign in first.")
			return
		}
		if err != nil {
			internalError(w, r, "look up session", err)
			return
		}
		if rt.need.perm != "" && !c.perms.Has(rt.need.perm) {
			writeError(w, http.StatusForbidden, "You lack the Permission "+string(rt.need.perm)+".")
			return
		}
		rt.h(w, r, c)
	})
}

// caller returns the User whose session cookie r carries, or
// store.ErrNotFound.
func (a *api) caller(r *http.Request) (*caller, error) {
	ck, err := r.Cookie(sessionCookie)
	if err != nil || ck.Value == "" {
		return nil, store.ErrNotFound
	}
	u, err := a.o.Store.SessionUser(r.Context(), ck.Value, time.Now())
	if err != nil {
		return nil, err
	}
	return &caller{user: u, perms: effective(u)}, nil
}

func effective(u store.User) access.Set {
	return access.Effective(access.Principal{Owner: u.Owner})
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type sessionUser struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Owner    bool   `json:"owner"`
}

type sessionInfo struct {
	User        sessionUser         `json:"user"`
	Permissions []access.Permission `json:"permissions"`
}

func newSessionInfo(u store.User) sessionInfo {
	return sessionInfo{
		User:        sessionUser{ID: u.ID, Username: u.Username, Owner: u.Owner},
		Permissions: effective(u).List(),
	}
}

func (a *api) setupStatus(w http.ResponseWriter, r *http.Request, _ *caller) {
	has, err := a.o.Store.HasUsers(r.Context())
	if err != nil {
		internalError(w, r, "check for Users", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"required": !has})
}

// setup creates the first User as an Owner and signs them in. Once the Host
// has a User it refuses: there is no open sign-up.
func (a *api) setup(w http.ResponseWriter, r *http.Request, _ *caller) {
	creds, ok := readCredentials(w, r)
	if !ok {
		return
	}
	if !usernamePattern.MatchString(creds.Username) {
		writeError(w, http.StatusBadRequest, "A username is 1 to 32 letters, digits, dots, dashes or underscores.")
		return
	}
	if len(creds.Password) < minPasswordLen {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("A password has at least %d characters.", minPasswordLen))
		return
	}
	hash, err := password.Hash(creds.Password)
	if err != nil {
		internalError(w, r, "hash password", err)
		return
	}
	u, err := a.o.Store.CreateFirstOwner(r.Context(), creds.Username, hash, time.Now())
	if errors.Is(err, store.ErrHasUsers) {
		writeError(w, http.StatusConflict, "This Host is already set up. Ask an Admin to add you as a User.")
		return
	}
	if err != nil {
		internalError(w, r, "create first Owner", err)
		return
	}
	slog.InfoContext(r.Context(), "first Owner created", "user_id", u.ID)
	a.startSession(w, r, u, http.StatusCreated)
}

// dummyHash is verified against when a username is unknown, so a failed
// sign-in takes as long whether or not the User exists.
var dummyHash = sync.OnceValue(func() string {
	h, err := password.Hash("acoustic-bot timing equaliser")
	if err != nil {
		panic(err)
	}
	return h
})

func (a *api) signIn(w http.ResponseWriter, r *http.Request, _ *caller) {
	creds, ok := readCredentials(w, r)
	if !ok {
		return
	}
	u, err := a.o.Store.UserByUsername(r.Context(), creds.Username)
	hash := u.PasswordHash
	switch {
	case errors.Is(err, store.ErrNotFound):
		hash = dummyHash()
	case err != nil:
		internalError(w, r, "look up User", err)
		return
	}
	match, err := password.Verify(creds.Password, hash)
	if err != nil {
		internalError(w, r, "verify password", err)
		return
	}
	if !match || u.ID == 0 {
		writeError(w, http.StatusUnauthorized, "Wrong username or password.")
		return
	}
	a.startSession(w, r, u, http.StatusOK)
}

func (a *api) session(w http.ResponseWriter, _ *http.Request, c *caller) {
	writeJSON(w, http.StatusOK, newSessionInfo(c.user))
}

// signOut ends the caller's session, if any, and clears the cookie. It is
// public so that a browser holding an expired cookie can still sign out.
func (a *api) signOut(w http.ResponseWriter, r *http.Request, _ *caller) {
	if ck, err := r.Cookie(sessionCookie); err == nil && ck.Value != "" {
		if err := a.o.Store.DeleteSession(r.Context(), ck.Value); err != nil {
			internalError(w, r, "delete session", err)
			return
		}
	}
	setSessionCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) startSession(w http.ResponseWriter, r *http.Request, u store.User, status int) {
	now := time.Now()
	token, err := a.o.Store.CreateSession(r.Context(), u.ID, now, now.Add(sessionLifetime))
	if err != nil {
		internalError(w, r, "create session", err)
		return
	}
	setSessionCookie(w, r, token, int(sessionLifetime/time.Second))
	writeJSON(w, status, newSessionInfo(u))
}

// setSessionCookie sets the session cookie, or clears it for maxAge < 0.
// The cookie is Secure when the request came in over HTTPS, directly or
// through a reverse proxy such as Traefik.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/api/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteStrictMode,
	})
}

func readCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	var c credentials
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&c); err != nil {
		writeError(w, http.StatusBadRequest, "Send a JSON object with username and password.")
		return credentials{}, false
	}
	return c, true
}

func internalError(w http.ResponseWriter, r *http.Request, what string, err error) {
	slog.ErrorContext(r.Context(), what, "err", err)
	writeError(w, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError))
}
