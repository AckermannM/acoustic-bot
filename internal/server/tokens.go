package server

// Who makes a request: the Companion App whose token it carries, or the
// User whose session cookie it carries; and how a token is refused.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// appUnknown refuses a token that is unknown or was revoked.
const appUnknown = "The token is unknown or was revoked. Authorise the app again."

// appOutsideInstance refuses an app on an Instance its grant doesn't
// cover, or on an unknown one when it is limited to some.
const appOutsideInstance = "The app may not use this Instance."

// appRefusal is the 403 for an app whose grant lacks every Scope a route
// admits apps by, or none for a route no app may call.
func appRefusal(ss []access.Scope) string {
	if len(ss) == 0 {
		return "A Companion App can't do this; sign in to the web UI."
	}
	names := make([]string, len(ss))
	for i, s := range ss {
		names[i] = string(s)
	}
	return "The app lacks the scope " + strings.Join(names, " or ") + "."
}

// bearerToken returns the token of the request's "Authorization: Bearer"
// header, if any.
func bearerToken(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

// caller returns who makes r: the Companion App whose token r carries,
// judged by it alone, or else the User whose session cookie it carries.
// Neither, or a token that is unknown or revoked, gives
// store.ErrNotFound.
func (a *api) caller(r *http.Request) (*caller, error) {
	if token, ok := bearerToken(r); ok {
		return a.appCaller(r.Context(), token)
	}
	ck, err := r.Cookie(sessionCookie)
	if err != nil || ck.Value == "" {
		return nil, store.ErrNotFound
	}
	u, err := a.o.Store.SessionUser(r.Context(), ck.Value, time.Now())
	if err != nil {
		return nil, err
	}
	return a.callerFor(r.Context(), u)
}

// noCaller is why a request has no caller, if it hasn't.
type noCaller int

// The reasons a request has no caller.
const (
	// callerFound: it has one.
	callerFound noCaller = iota
	// appRevoked: its token is unknown or was revoked, or its User is
	// gone.
	appRevoked
	// signedOut: it carries neither a token nor a session that is still
	// on.
	signedOut
	// lookupFailed: looking the caller up failed with an error.
	lookupFailed
)

// whoIs returns who makes r, as caller does, or why nobody does: the one
// place that tells a revoked token from a missing session, for the guard
// and the events WebSocket alike. err is set only with lookupFailed.
func (a *api) whoIs(r *http.Request) (*caller, noCaller, error) {
	c, err := a.caller(r)
	_, byApp := bearerToken(r)
	switch {
	case err == nil:
		return c, callerFound, nil
	case errors.Is(err, store.ErrNotFound) && byApp:
		return nil, appRevoked, nil
	case errors.Is(err, store.ErrNotFound):
		return nil, signedOut, nil
	default:
		return nil, lookupFailed, err
	}
}

// appCaller returns the Companion App whose token is token, acting for
// its User with the User's Permissions as they are now, cut down to its
// Scopes. It records the token's use.
func (a *api) appCaller(ctx context.Context, token string) (*caller, error) {
	g, u, err := a.o.Store.AppGrantByToken(ctx, token, time.Now())
	if err != nil {
		return nil, err
	}
	c, err := a.callerFor(ctx, u)
	if err != nil {
		return nil, err
	}
	c.app = &g
	c.perms = c.perms.Admitted(g.Scopes)
	return c, nil
}
