package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/egress/wire"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

const (
	maxEgressNameLen = 64
	// egressCheckTimeout bounds the Test button's yt-dlp check.
	egressCheckTimeout = 90 * time.Second
)

// egressInfo is an Egress as the API shows it.
type egressInfo struct {
	ID         int64       `json:"id"`
	Name       string      `json:"name"`
	Owner      egressOwner `json:"owner"`
	Connected  bool        `json:"connected"`
	LastSeenAt *time.Time  `json:"lastSeenAt"`
	BytesUp    int64       `json:"bytesUp"`
	BytesDown  int64       `json:"bytesDown"`
	Paused     bool        `json:"paused"`
	CreatedAt  time.Time   `json:"createdAt"`
	// SharedWithYou is set for an Egress someone else shared with the
	// caller: they may use and test it, not pause or revoke it.
	SharedWithYou bool `json:"sharedWithYou"`
}

// egressOwner is the User who paired an Egress.
type egressOwner struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

func (a *api) egressInfo(e store.Egress) egressInfo {
	info := egressInfo{
		ID:        e.ID,
		Name:      e.Name,
		Owner:     egressOwner{ID: e.Owner, Username: e.OwnerName},
		Connected: a.o.Egresses.Connected(e.ID),
		BytesUp:   e.BytesUp,
		BytesDown: e.BytesDown,
		Paused:    e.Paused,
		CreatedAt: e.CreatedAt,
	}
	if !e.LastSeen.IsZero() {
		seen := e.LastSeen
		info.LastSeenAt = &seen
	}
	return info
}

// sees reports whether c may see e: their own, or any for an Owner.
func (c *caller) sees(e store.Egress) bool {
	return c.user.Owner || e.Owner == c.user.ID
}

// listEgresses lists the Egresses the caller may see: their own, those
// shared with them, or every one for an Owner.
func (a *api) listEgresses(w http.ResponseWriter, r *http.Request, c *caller) {
	all, err := a.o.Store.Egresses(r.Context())
	if err != nil {
		internalError(w, r, "list Egresses", err)
		return
	}
	usable, err := a.o.Store.UsableEgresses(r.Context(), c.user.ID, time.Now())
	if err != nil {
		internalError(w, r, "list Egresses shared with the caller", err)
		return
	}
	shared := map[int64]bool{}
	for _, u := range usable {
		shared[u.ID] = !u.Own
	}
	out := []egressInfo{}
	for _, e := range all {
		if c.sees(e) || shared[e.ID] {
			info := a.egressInfo(e)
			info.SharedWithYou = shared[e.ID]
			out = append(out, info)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// createEgressPairing is Add egress: it issues a one-time pairing token for
// a new Egress of the caller's.
func (a *api) createEgressPairing(w http.ResponseWriter, r *http.Request, c *caller) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Send a JSON object with the Egress's name.")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > maxEgressNameLen {
		writeError(w, http.StatusBadRequest, "An Egress's name is 1 to 64 characters.")
		return
	}
	token, expires, err := a.o.Store.CreateEgressPairing(r.Context(), c.user.ID, name, time.Now())
	if err != nil {
		internalError(w, r, "create Egress pairing", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "expiresAt": expires})
}

// pairEgress is called by an Egress, not a User: it exchanges a pairing
// token for the Egress's long-lived credential, once.
func (a *api) pairEgress(w http.ResponseWriter, r *http.Request, _ *caller) {
	var body wire.Pairing
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&body); err != nil || body.Token == "" {
		writeError(w, http.StatusBadRequest, "Send a JSON object with the pairing token.")
		return
	}
	e, cred, err := a.o.Store.PairEgress(r.Context(), strings.TrimSpace(body.Token), time.Now())
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "This pairing token is wrong, used or expired.")
		return
	}
	if err != nil {
		internalError(w, r, "pair Egress", err)
		return
	}
	slog.InfoContext(r.Context(), "Egress paired", "egress", e.ID, "owner", e.Owner)
	if owner, err := a.o.Store.User(r.Context(), e.Owner); err == nil {
		a.record(r, owner, activity.EgressPaired, e.Name, "")
	} else {
		slog.ErrorContext(r.Context(), "look up the Egress's owner", "egress", e.ID, "err", err)
	}
	writeJSON(w, http.StatusCreated, wire.Paired{ID: e.ID, Name: e.Name, Credential: cred})
}

// egressTunnel is where a paired Egress opens its tunnel: a WebSocket,
// authenticated by its credential, carrying yamux.
func (a *api) egressTunnel(w http.ResponseWriter, r *http.Request, _ *caller) {
	cred, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || cred == "" {
		writeError(w, http.StatusUnauthorized, "An Egress authenticates with its credential.")
		return
	}
	e, err := a.o.Store.EgressByCredential(r.Context(), cred)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "Unknown or revoked Egress.")
		return
	}
	if err != nil {
		internalError(w, r, "look up Egress", err)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(wire.MaxMessage)
	// The tunnel outlives no request: it ends with the connection.
	ctx := r.Context()
	conn := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	a.egressSeen(e.ID)
	slog.InfoContext(ctx, "Egress connected", "egress", e.ID)
	_ = a.o.Egresses.Serve(ctx, e.ID, conn, nil)
	a.egressSeen(e.ID)
	slog.InfoContext(ctx, "Egress disconnected", "egress", e.ID)
}

func (a *api) egressSeen(id int64) {
	err := a.o.Store.EgressSeen(context.Background(), id, time.Now())
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("record Egress seen", "egress", id, "err", err)
	}
}

// pathEgress returns the Egress the path's {id} names if c may see it,
// else answers 404.
func (a *api) pathEgress(w http.ResponseWriter, r *http.Request, c *caller) (store.Egress, bool) {
	id, ok := pathID(w, r, "No such Egress.")
	if !ok {
		return store.Egress{}, false
	}
	e, err := a.o.Store.Egress(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !c.sees(e)) {
		writeError(w, http.StatusNotFound, "No such Egress.")
		return store.Egress{}, false
	}
	if err != nil {
		internalError(w, r, "look up Egress", err)
		return store.Egress{}, false
	}
	return e, true
}

// revokeEgress removes an Egress: its owner's, or any for an Owner. Its
// credential stops working and its tunnel closes.
func (a *api) revokeEgress(w http.ResponseWriter, r *http.Request, c *caller) {
	e, ok := a.pathEgress(w, r, c)
	if !ok {
		return
	}
	err := a.o.Store.DeleteEgress(r.Context(), e.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		internalError(w, r, "delete Egress", err)
		return
	}
	a.o.Egresses.Disconnect(e.ID)
	slog.InfoContext(r.Context(), "Egress revoked", "egress", e.ID, "by", c.user.ID)
	a.record(r, c.user, activity.EgressRemoved, e.Name, "")
	w.WriteHeader(http.StatusNoContent)
}

// editEgress pauses or resumes an Egress: its owner's, or any for an
// Owner. A paused Egress carries no new job; jobs under way carry on.
func (a *api) editEgress(w http.ResponseWriter, r *http.Request, c *caller) {
	e, ok := a.pathEgress(w, r, c)
	if !ok {
		return
	}
	var body struct {
		Paused *bool `json:"paused"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&body); err != nil || body.Paused == nil {
		writeError(w, http.StatusBadRequest, `Send a JSON object with "paused".`)
		return
	}
	if *body.Paused != e.Paused {
		err := a.o.Store.SetEgressPaused(r.Context(), e.ID, *body.Paused)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "No such Egress.")
			return
		}
		if err != nil {
			internalError(w, r, "pause Egress", err)
			return
		}
		e.Paused = *body.Paused
		action := activity.EgressResumed
		if e.Paused {
			action = activity.EgressPaused
		}
		a.record(r, c.user, action, e.Name, "")
	}
	writeJSON(w, http.StatusOK, a.egressInfo(e))
}

// egressShareInfo is an Egress's share with a User as the API shows it.
// A null quota is unlimited.
type egressShareInfo struct {
	User         egressOwner `json:"user"`
	MaxDownloads *int        `json:"maxDownloads"`
	MaxMB        *int        `json:"maxMB"`
	CreatedAt    time.Time   `json:"createdAt"`
}

func shareInfo(sh store.EgressShare) egressShareInfo {
	info := egressShareInfo{User: egressOwner{ID: sh.User, Username: sh.Username}, CreatedAt: sh.CreatedAt}
	if sh.MaxDownloads > 0 {
		info.MaxDownloads = &sh.MaxDownloads
	}
	if sh.MaxMB > 0 {
		info.MaxMB = &sh.MaxMB
	}
	return info
}

// listEgressShares lists who an Egress is shared with, for whoever may
// see it.
func (a *api) listEgressShares(w http.ResponseWriter, r *http.Request, c *caller) {
	e, ok := a.pathEgress(w, r, c)
	if !ok {
		return
	}
	shares, err := a.o.Store.EgressShares(r.Context(), e.ID)
	if err != nil {
		internalError(w, r, "list Egress shares", err)
		return
	}
	out := make([]egressShareInfo, 0, len(shares))
	for _, sh := range shares {
		out = append(out, shareInfo(sh))
	}
	writeJSON(w, http.StatusOK, out)
}

// maxQuota bounds a share's quota, in downloads or MB a day.
const maxQuota = 1_000_000

// ownedEgress returns the Egress the path names if c paired it. An Owner
// sees every Egress but shares only their own, so is refused with 403.
func (a *api) ownedEgress(w http.ResponseWriter, r *http.Request, c *caller) (store.Egress, bool) {
	e, ok := a.pathEgress(w, r, c)
	if ok && e.Owner != c.user.ID {
		writeError(w, http.StatusForbidden, "Only the User who paired an Egress can share it.")
		return store.Egress{}, false
	}
	return e, ok
}

// shareEgress shares the caller's Egress with one User, or changes the
// quota of an existing share. Shares go to individual Users only, never
// to Roles or Guests.
func (a *api) shareEgress(w http.ResponseWriter, r *http.Request, c *caller) {
	e, ok := a.ownedEgress(w, r, c)
	if !ok {
		return
	}
	var body struct {
		Username     string `json:"username"`
		MaxDownloads *int   `json:"maxDownloads"`
		MaxMB        *int   `json:"maxMB"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || strings.TrimSpace(body.Username) == "" {
		writeError(w, http.StatusBadRequest, "Send a JSON object with the username of the User to share with, and optionally maxDownloads and maxMB a day.")
		return
	}
	sh := store.EgressShare{Egress: e.ID}
	for _, q := range []struct {
		in  *int
		out *int
	}{{body.MaxDownloads, &sh.MaxDownloads}, {body.MaxMB, &sh.MaxMB}} {
		if q.in == nil {
			continue
		}
		if *q.in < 0 || *q.in > maxQuota {
			writeError(w, http.StatusBadRequest, "A quota is 0 (unlimited) to 1000000 a day.")
			return
		}
		*q.out = *q.in
	}
	u, err := a.o.Store.UserByUsername(r.Context(), strings.TrimSpace(body.Username))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such User.")
		return
	}
	if err != nil {
		internalError(w, r, "look up User", err)
		return
	}
	sh.User = u.ID
	existing, err := a.o.Store.EgressShares(r.Context(), e.ID)
	if err != nil {
		internalError(w, r, "list Egress shares", err)
		return
	}
	i := slices.IndexFunc(existing, func(x store.EgressShare) bool { return x.User == u.ID })
	err = a.o.Store.ShareEgress(r.Context(), sh)
	switch {
	case errors.Is(err, store.ErrShareWithOwner):
		writeError(w, http.StatusBadRequest, "An Egress is always its owner's to use.")
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "No such Egress or User.")
		return
	case err != nil:
		internalError(w, r, "share Egress", err)
		return
	}
	sh.Username = u.Username
	status, action := http.StatusCreated, activity.EgressShared
	sh.CreatedAt = time.Now()
	if i >= 0 {
		status, action = http.StatusOK, activity.EgressShareEdited
		sh.CreatedAt = existing[i].CreatedAt
	}
	a.record(r, c.user, action, e.Name+" with "+u.Username, "")
	writeJSON(w, status, shareInfo(sh))
}

// unshareEgress revokes a share of the caller's Egress. Jobs under way
// carry on; no new one uses it.
func (a *api) unshareEgress(w http.ResponseWriter, r *http.Request, c *caller) {
	e, ok := a.ownedEgress(w, r, c)
	if !ok {
		return
	}
	userID, ok := pathInt(w, r, "user", "No such share.")
	if !ok {
		return
	}
	u, err := a.o.Store.User(r.Context(), userID)
	if err == nil {
		err = a.o.Store.UnshareEgress(r.Context(), e.ID, userID)
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such share.")
		return
	}
	if err != nil {
		internalError(w, r, "revoke Egress share", err)
		return
	}
	a.record(r, c.user, activity.EgressUnshared, e.Name+" with "+u.Username, "")
	w.WriteHeader(http.StatusNoContent)
}

// egressUseInfo is one job in an Egress's usage log. UserID is null for a
// Host job, or once the User is deleted.
type egressUseInfo struct {
	UserID *int64    `json:"userId"`
	Who    string    `json:"who"`
	URL    string    `json:"url"`
	At     time.Time `json:"at"`
	Bytes  int64     `json:"bytes"`
}

// listEgressUses returns an Egress's usage log of the last 30 days, newest
// first, for whoever may see the Egress.
func (a *api) listEgressUses(w http.ResponseWriter, r *http.Request, c *caller) {
	e, ok := a.pathEgress(w, r, c)
	if !ok {
		return
	}
	uses, err := a.o.Store.EgressUses(r.Context(), e.ID)
	if err != nil {
		internalError(w, r, "list Egress uses", err)
		return
	}
	out := make([]egressUseInfo, 0, len(uses))
	for _, u := range uses {
		info := egressUseInfo{Who: u.Who, URL: u.URL, At: u.At, Bytes: u.Bytes}
		if u.User != 0 {
			id := u.User
			info.UserID = &id
		}
		out = append(out, info)
	}
	writeJSON(w, http.StatusOK, out)
}

// egressTestPurpose names the Test button's check in the usage log.
const egressTestPurpose = "Test"

// testEgress runs a short yt-dlp check through the Egress, as any job of
// the caller's would go: only through one they paired or that is shared
// with them (an Owner sees every Egress but uses only those), within
// their quota, and into the usage log.
func (a *api) testEgress(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "No such Egress.")
	if !ok {
		return
	}
	e, err := a.o.Store.Egress(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Egress.")
		return
	}
	if err != nil {
		internalError(w, r, "look up Egress", err)
		return
	}
	exit, err := a.o.Routes.Route(r.Context(), egress.Job{User: c.user.ID, Egress: e.ID, Purpose: egressTestPurpose, URL: egress.CheckURL})
	switch {
	case errors.Is(err, egress.ErrNoEgress) && !c.sees(e):
		writeError(w, http.StatusNotFound, "No such Egress.")
		return
	case errors.Is(err, egress.ErrNoEgress):
		writeError(w, http.StatusForbidden, "You may test only an Egress you paired or that is shared with you.")
		return
	case errors.Is(err, egress.ErrOffline):
		writeError(w, http.StatusConflict, "The Egress isn't connected.")
		return
	case errors.Is(err, egress.ErrPaused):
		writeError(w, http.StatusConflict, "The Egress is paused: resume it to test it.")
		return
	case errors.Is(err, egress.ErrQuotaUsed):
		writeError(w, http.StatusConflict, "Your daily quota on this Egress is used up.")
		return
	case err != nil:
		internalError(w, r, "route the Egress test", err)
		return
	}
	defer exit.Done(context.WithoutCancel(r.Context()))
	ctx, cancel := context.WithTimeout(r.Context(), egressCheckTimeout)
	defer cancel()
	start := time.Now()
	msg, err := a.o.EgressCheck(ctx, exit.Proxy())
	res := map[string]any{"ok": err == nil, "message": msg, "durationMs": time.Since(start).Milliseconds()}
	if err != nil {
		res["message"] = err.Error()
	}
	writeJSON(w, http.StatusOK, res)
}
