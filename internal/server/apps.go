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
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// maxAppName is the longest name a Companion App may have, in characters.
const maxAppName = 64

// My apps: a User's own Companion App grants. They need a session, so an
// app can neither list nor revoke apps, and the Companion Apps switch on.
var (
	myAppsNeed        = signedIn.when(feature.CompanionApps)
	personalTokenNeed = requires(access.AuthoriseCompanion).when(feature.CompanionApps)
)

// appInfo is a Companion App grant as My apps shows it. Its token is
// never shown again after the answer that creates it.
type appInfo struct {
	ID     int64          `json:"id"`
	Name   string         `json:"name"`
	Kind   store.AppKind  `json:"kind"`
	Scopes []access.Scope `json:"scopes"`
	// Instances are the Instances it may use; null for all.
	Instances  []int64    `json:"instances"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

func newAppInfo(g store.AppGrant) appInfo {
	info := appInfo{ID: g.ID, Name: g.Name, Kind: g.Kind, Scopes: g.Scopes, Instances: g.Instances.IDs(), CreatedAt: g.CreatedAt}
	if !g.LastUsed.IsZero() {
		info.LastUsedAt = &g.LastUsed
	}
	return info
}

// newApp is a Companion App grant created, with its token, which it
// shows once.
type newApp struct {
	appInfo
	Token string `json:"token"`
}

// listApps lists the caller's own Companion App grants, without tokens.
func (a *api) listApps(w http.ResponseWriter, r *http.Request, c *caller) {
	gs, err := a.o.Store.AppGrants(r.Context(), c.user.ID)
	if err != nil {
		internalError(w, r, "list Companion Apps", err)
		return
	}
	out := make([]appInfo, 0, len(gs))
	for _, g := range gs {
		out = append(out, newAppInfo(g))
	}
	writeJSON(w, http.StatusOK, out)
}

// appRequest asks for a personal token.
type appRequest struct {
	Name   string         `json:"name"`
	Scopes []access.Scope `json:"scopes"`
	// Instances limit it to some Instances; none for all.
	Instances []int64 `json:"instances"`
}

const appRequestHint = "Send a JSON object with name, scopes and optionally instances."

// appName returns the name an app asked for, trimmed, or answers 400 when
// it isn't 1 to maxAppName characters: for a personal token and a pairing
// alike.
func appName(w http.ResponseWriter, raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > maxAppName {
		writeError(w, http.StatusBadRequest, "Name the app in 1 to "+strconv.Itoa(maxAppName)+" characters.")
		return "", false
	}
	return name, true
}

// readAppGrant reads what a new grant of kind may do from the body, or
// answers 400.
func readAppGrant(w http.ResponseWriter, r *http.Request, c *caller, kind store.AppKind) (store.AppGrant, bool) {
	var req appRequest
	if !readJSON(w, r, &req, appRequestHint) {
		return store.AppGrant{}, false
	}
	name, ok := appName(w, req.Name)
	if !ok {
		return store.AppGrant{}, false
	}
	if !validScopes(w, req.Scopes) {
		return store.AppGrant{}, false
	}
	return store.AppGrant{User: c.user.ID, Name: name, Kind: kind, Scopes: access.OrderedScopes(req.Scopes), Instances: store.InstancesOrAll(req.Instances)}, true
}

// createPersonalToken authorises a personal token for the caller and
// answers with it, the one time it is shown.
func (a *api) createPersonalToken(w http.ResponseWriter, r *http.Request, c *caller) {
	g, ok := readAppGrant(w, r, c, store.AppPersonal)
	if !ok {
		return
	}
	a.authoriseApp(w, r, c, g)
}

// authoriseApp creates the grant g and answers 201 with it and its token.
func (a *api) authoriseApp(w http.ResponseWriter, r *http.Request, c *caller, g store.AppGrant) {
	if g, token, ok := a.createApp(w, r, c, g); ok {
		writeJSON(w, http.StatusCreated, newApp{appInfo: newAppInfo(g), Token: token})
	}
}

// createApp creates the grant g and records it, returning it with its
// token, or answers with why it can't.
func (a *api) createApp(w http.ResponseWriter, r *http.Request, c *caller, g store.AppGrant) (store.AppGrant, string, bool) {
	g, token, err := a.o.Store.CreateAppGrant(r.Context(), g, a.o.Now())
	if errors.Is(err, store.ErrNotFound) {
		noSuchInstance(w)
		return store.AppGrant{}, "", false
	}
	if err != nil {
		internalError(w, r, "authorise Companion App", err)
		return store.AppGrant{}, "", false
	}
	slog.InfoContext(r.Context(), "Companion App authorised", "app", g.ID, "kind", g.Kind, "by", c.user.ID)
	a.record(r, c.user, activity.AppAuthorised, g.Name, "")
	return g, token, true
}

// revokeApp revokes one of the caller's own Companion App grants: its
// token stops working on its next request, and its events WebSockets
// close.
func (a *api) revokeApp(w http.ResponseWriter, r *http.Request, c *caller) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, noSuchApp)
		return
	}
	g, err := a.o.Store.DeleteAppGrant(r.Context(), c.user.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, noSuchApp)
		return
	}
	if err != nil {
		internalError(w, r, "revoke Companion App", err)
		return
	}
	slog.InfoContext(r.Context(), "Companion App revoked", "app", g.ID, "by", c.user.ID)
	a.accessChanged.wake()
	a.record(r, c.user, activity.AppRevoked, g.Name, "")
	w.WriteHeader(http.StatusNoContent)
}

const noSuchApp = "You have no such app."
