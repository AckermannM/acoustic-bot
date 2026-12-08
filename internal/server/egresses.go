package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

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
	CreatedAt  time.Time   `json:"createdAt"`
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

// listEgresses lists the Egresses the caller may see.
func (a *api) listEgresses(w http.ResponseWriter, r *http.Request, c *caller) {
	all, err := a.o.Store.Egresses(r.Context())
	if err != nil {
		internalError(w, r, "list Egresses", err)
		return
	}
	out := []egressInfo{}
	for _, e := range all {
		if c.sees(e) {
			out = append(out, a.egressInfo(e))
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
	w.WriteHeader(http.StatusNoContent)
}

// testEgress runs a short yt-dlp check through the Egress. Only its owner
// may: an Owner sees every Egress but uses only those shared with them.
func (a *api) testEgress(w http.ResponseWriter, r *http.Request, c *caller) {
	e, ok := a.pathEgress(w, r, c)
	if !ok {
		return
	}
	if e.Owner != c.user.ID {
		writeError(w, http.StatusForbidden, "Only the User who paired an Egress can test it.")
		return
	}
	lease, err := a.o.Egresses.Lease(e.ID)
	if errors.Is(err, egress.ErrOffline) {
		writeError(w, http.StatusConflict, "The Egress isn't connected.")
		return
	}
	if err != nil {
		internalError(w, r, "lease Egress", err)
		return
	}
	defer lease.Release()
	ctx, cancel := context.WithTimeout(r.Context(), egressCheckTimeout)
	defer cancel()
	start := time.Now()
	msg, err := a.o.EgressCheck(ctx, lease.URL())
	res := map[string]any{"ok": err == nil, "message": msg, "durationMs": time.Since(start).Milliseconds()}
	if err != nil {
		res["message"] = err.Error()
	}
	writeJSON(w, http.StatusOK, res)
}
