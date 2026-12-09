package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/feature"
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
// or a session whose User holds one of some Permissions, on the Host or on
// the Instance the path names.
type need struct {
	signedIn bool
	perms    []access.Permission
	// onInstance checks perms on the Instance named by the path's {id},
	// so Grants for that Instance count.
	onInstance bool
	// anyInstance also counts perms held on any one Instance, through an
	// Instance-scoped Grant, as well as on the Host.
	anyInstance bool
	// all asks for every one of perms, not any.
	all bool
	// owner asks for an Owner, whatever their Grants.
	owner bool
	// egress means the caller is an Egress, not a User: the handler
	// checks its credential, and sessions don't count.
	egress bool
	// features are the Feature switches that must be on. One that is off
	// refuses everyone with 409 and its reason, before anything else is
	// checked (ADR-0004).
	features []feature.ID
	// scopes admit a Companion App's token whose grant holds any of
	// them, on top of the Permissions; none refuses every token. A route
	// the PRD doesn't open to apps has none.
	scopes []access.Scope
}

// withScope returns n that also admits a Companion App whose grant
// holds any of the Scopes ss.
func (n need) withScope(ss ...access.Scope) need {
	n.scopes = append(slices.Clip(n.scopes), ss...)
	return n
}

// when returns n that also needs the feature id on.
func (n need) when(id feature.ID) need {
	n.features = append(slices.Clip(n.features), id)
	return n
}

var (
	public   = need{}
	signedIn = need{signedIn: true}
	// ownerOnly is for what the PRD reserves to Owners, such as the SMTP
	// settings and their credentials.
	ownerOnly = need{signedIn: true, owner: true}
	byEgress  = need{egress: true}
)

// requires asks for a session whose User holds any of ps on the Host.
func requires(ps ...access.Permission) need { return need{signedIn: true, perms: ps} }

// onInstance asks for a session whose User holds any of ps on the
// Instance the path's {id} names.
func onInstance(ps ...access.Permission) need {
	return need{signedIn: true, perms: ps, onInstance: true}
}

// onInstanceAll asks for a session whose User holds every one of ps on
// the Instance the path's {id} names.
func onInstanceAll(ps ...access.Permission) need {
	return need{signedIn: true, perms: ps, onInstance: true, all: true}
}

// anywhere asks for a session whose User holds any of ps on the Host or
// on any one Instance.
func anywhere(ps ...access.Permission) need {
	return need{signedIn: true, perms: ps, anyInstance: true}
}

// allows reports whether perms meet n's Permissions.
func (n need) allows(perms access.Set) bool {
	if len(n.perms) == 0 {
		return true
	}
	if n.all {
		return perms.HasAll(n.perms...)
	}
	return perms.HasAny(n.perms...)
}

// mayChange reports whether c may change something createdBy made, which
// the "own" and "any" Permissions guard: any, or own for what c made.
func (c *caller) mayChange(own, anyOf access.Permission, createdBy int64) bool {
	return c.perms.MayChange(own, anyOf, createdBy, c.user.ID)
}

func (n need) String() string {
	switch {
	case n.owner:
		return "Owner"
	case len(n.perms) > 0:
		names := make([]string, len(n.perms))
		for i, p := range n.perms {
			names[i] = string(p)
		}
		sep := " or "
		if n.all {
			sep = " and "
		}
		s := strings.Join(names, sep)
		switch {
		case n.onInstance:
			s += " on the Instance"
		case n.anyInstance:
			s += " on the Host or any Instance"
		}
		return s
	case n.signedIn:
		return "signed-in"
	case n.egress:
		return "egress"
	default:
		return "public"
	}
}

// caller is the signed-in User making a request, in person or through a
// Companion App.
type caller struct {
	user   store.User
	policy access.Policy
	// perms are the caller's Permissions on the Host: the User's, cut
	// down to what an app's Scopes admit.
	perms access.Set
	// app is the grant of the Companion App whose token the request
	// carries; nil for a session.
	app *store.AppGrant
}

// principal is the caller as the Policy sees them. The web UI doesn't know
// which server groups a User is in: that needs a linked Voice identity
// and is worked out in voice-server chat.
func (c *caller) principal() access.Principal {
	return access.Principal{Owner: c.user.Owner, User: c.user.ID}
}

// on returns the caller's Permissions on in. An app has none on an
// Instance its grant doesn't cover, and only what its Scopes admit on one
// it does.
func (c *caller) on(in store.Instance) access.Set {
	s := c.policy.On(c.principal(), access.Instance{ID: in.ID, VoiceServer: in.Settings.ServerAddress})
	return c.app.Cut(s, in.ID)
}

// mayAt reports whether c may use in and meets n's Permissions there. It
// filters the Instances "where I am" finds.
func (c *caller) mayAt(n need, in store.Instance) bool {
	return c.mayUse(in.ID) && n.allows(c.on(in))
}

// onUnknown returns the Permissions to check c against for an Instance
// that doesn't exist: those on the Host, so that a refusal doesn't tell
// whether it exists. For an app limited to some Instances, that is none,
// as for any Instance outside them.
func (c *caller) onUnknown() access.Set {
	if c.limited() {
		return access.Set{}
	}
	return c.perms
}

// limited reports whether c is an app limited to some Instances.
func (c *caller) limited() bool { return c.app.Limited() }

// mayUse reports whether c may use the Instance id at all: always for a
// session, and for an app if its grant covers it. Listing Instances and
// "where I am" keep only those c may use.
func (c *caller) mayUse(id int64) bool { return c.app.Covers(id) }

// hearsOfInstance reports whether c hears of the Instance id on the
// events WebSocket: a session always, an app with playback:read if its
// grant covers it.
func (c *caller) hearsOfInstance(id int64) bool {
	return c.app.Allows(access.ScopePlaybackRead) && c.app.Covers(id)
}

// callerFor looks up what u may do.
func (a *api) callerFor(ctx context.Context, u store.User) (*caller, error) {
	p, err := a.o.Store.Policy(ctx)
	if err != nil {
		return nil, err
	}
	c := &caller{user: u, policy: p}
	c.perms = p.Host(c.principal())
	return c, nil
}

type handler func(w http.ResponseWriter, r *http.Request, c *caller)

// route is one /api/v1 endpoint. Every route declares its need.
type route struct {
	pattern string
	need    need
	h       handler
}

// guard runs rt's handler only for a caller who meets its need. A refused
// request never reaches the handler, so it changes nothing. A feature
// switched off is refused first, to everyone: off means off, whoever asks.
func (a *api) guard(rt route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, id := range rt.need.features {
			if !a.featureOn(w, r, id) {
				return
			}
		}
		if !rt.need.signedIn {
			rt.h(w, r, nil)
			return
		}
		_, byApp := bearerToken(r)
		// Off, a token is refused with 409 rather than 401, so the app
		// keeps it for when Companion Apps are back.
		if byApp && !a.featureOn(w, r, feature.CompanionApps) {
			return
		}
		c, missing, err := a.whoIs(r)
		switch missing {
		case appRevoked:
			writeError(w, http.StatusUnauthorized, appUnknown)
			return
		case signedOut:
			writeError(w, http.StatusUnauthorized, "Sign in first.")
			return
		case lookupFailed:
			internalError(w, r, "look up session", err)
			return
		}
		if !c.app.AllowsAny(rt.need.scopes) {
			writeError(w, http.StatusForbidden, appRefusal(rt.need.scopes))
			return
		}
		if rt.need.owner && !c.user.Owner {
			writeError(w, http.StatusForbidden, "Only an Owner may do this.")
			return
		}
		perms := c.perms
		if rt.need.onInstance {
			// An unknown Instance is checked against the Host-wide
			// Permissions, so a refusal doesn't tell whether it exists.
			in, err := a.pathInstance(r)
			switch {
			case err == nil:
				perms = c.on(in)
			case !errors.Is(err, store.ErrNotFound):
				internalError(w, r, "look up Instance", err)
				return
			default:
				perms = c.onUnknown()
			}
			// A route that asks no Permission there still refuses an app
			// the Instance is outside of, known or not.
			if (err == nil && !c.mayUse(in.ID)) || (err != nil && c.limited()) {
				writeError(w, http.StatusForbidden, appOutsideInstance)
				return
			}
		}
		allowed := rt.need.allows(perms)
		if rt.need.anyInstance {
			if allowed, err = a.allowedAnywhere(r.Context(), rt.need, c); err != nil {
				internalError(w, r, "list Instances", err)
				return
			}
		}
		if !allowed {
			writeError(w, http.StatusForbidden, "You lack the Permission "+rt.need.String()+".")
			return
		}
		rt.h(w, r, c)
	})
}

// allowedAnywhere reports whether c meets n's Permissions on the Host or,
// for a need that counts them, on one of the Host's Instances.
func (a *api) allowedAnywhere(ctx context.Context, n need, c *caller) (bool, error) {
	if allowed := n.allows(c.perms); allowed || !n.anyInstance {
		return allowed, nil
	}
	all, err := a.o.Store.Instances(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(all, func(in store.Instance) bool { return n.allows(c.on(in)) }), nil
}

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
	// Email is the User's confirmed address, PendingEmail one waiting for
	// its confirmation link; nil for none.
	Email        *string `json:"email"`
	PendingEmail *string `json:"pendingEmail"`
}

// sessionInfo is what the web UI learns about the signed-in caller.
func (a *api) sessionInfo(ctx context.Context, c *caller) (sessionInfo, error) {
	e, err := a.o.Store.UserEmail(ctx, c.user.ID, time.Now())
	if err != nil {
		return sessionInfo{}, err
	}
	return sessionInfo{
		User:         sessionUser{ID: c.user.ID, Username: c.user.Username, Owner: c.user.Owner},
		Permissions:  c.perms.List(),
		Email:        nonEmpty(e.Address),
		PendingEmail: nonEmpty(e.Pending),
	}, nil
}

// nonEmpty returns a pointer to s, or nil for "".
func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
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
	hash, ok := newCredentials(w, r, creds)
	if !ok {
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
	if a.startSession(w, r, u, http.StatusOK) {
		a.record(r, u, activity.SignedIn, "", "")
	}
}

func (a *api) session(w http.ResponseWriter, r *http.Request, c *caller) {
	a.writeSession(w, r, c, http.StatusOK)
}

func (a *api) writeSession(w http.ResponseWriter, r *http.Request, c *caller, status int) {
	info, err := a.sessionInfo(r.Context(), c)
	if err != nil {
		internalError(w, r, "look up session", err)
		return
	}
	writeJSON(w, status, info)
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

// startSession signs u in and answers with status, reporting whether it
// did.
func (a *api) startSession(w http.ResponseWriter, r *http.Request, u store.User, status int) bool {
	now := time.Now()
	token, err := a.o.Store.CreateSession(r.Context(), u.ID, now, now.Add(sessionLifetime))
	if err != nil {
		internalError(w, r, "create session", err)
		return false
	}
	c, err := a.callerFor(r.Context(), u)
	if err != nil {
		internalError(w, r, "look up Permissions", err)
		return false
	}
	setSessionCookie(w, r, token, int(sessionLifetime/time.Second))
	a.writeSession(w, r, c, status)
	return true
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

// newCredentials checks the username and password for a new User and
// hashes the password, or answers 400.
func newCredentials(w http.ResponseWriter, r *http.Request, creds credentials) (hash string, ok bool) {
	if !usernamePattern.MatchString(creds.Username) {
		writeError(w, http.StatusBadRequest, "A username is 1 to 32 letters, digits, dots, dashes or underscores.")
		return "", false
	}
	return newPassword(w, r, creds.Password)
}

// newPassword checks a new password and hashes it, or answers 400.
func newPassword(w http.ResponseWriter, r *http.Request, pw string) (hash string, ok bool) {
	if len(pw) < minPasswordLen {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("A password has at least %d characters.", minPasswordLen))
		return "", false
	}
	hash, err := password.Hash(pw)
	if err != nil {
		internalError(w, r, "hash password", err)
		return "", false
	}
	return hash, true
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
