package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

// voiceIdentityInfo is a linked Voice identity as the API shows it.
type voiceIdentityInfo struct {
	ID        int64     `json:"id"`
	UID       string    `json:"uid"`
	CreatedAt time.Time `json:"createdAt"`
}

func newVoiceIdentityInfo(v store.VoiceIdentity) voiceIdentityInfo {
	return voiceIdentityInfo{ID: v.ID, UID: v.UID, CreatedAt: v.CreatedAt}
}

type linkCode struct {
	// Code is what the User sends to an Instance in chat with the link
	// command.
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// createLinkCode issues the caller a code to link a Voice identity with,
// in place of any earlier one.
func (a *api) createLinkCode(w http.ResponseWriter, r *http.Request, c *caller) {
	code, expires, err := a.o.Store.CreateLinkCode(r.Context(), c.user.ID, time.Now())
	if err != nil {
		internalError(w, r, "create link code", err)
		return
	}
	writeJSON(w, http.StatusCreated, linkCode{Code: code, ExpiresAt: expires})
}

func (a *api) listOwnVoiceIdentities(w http.ResponseWriter, r *http.Request, c *caller) {
	a.writeVoiceIdentities(w, r, c.user.ID)
}

func (a *api) writeVoiceIdentities(w http.ResponseWriter, r *http.Request, userID int64) {
	vis, err := a.o.Store.UserVoiceIdentities(r.Context(), userID)
	if err != nil {
		internalError(w, r, "list Voice identities", err)
		return
	}
	out := make([]voiceIdentityInfo, 0, len(vis))
	for _, v := range vis {
		out = append(out, newVoiceIdentityInfo(v))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) unlinkOwnVoiceIdentity(w http.ResponseWriter, r *http.Request, c *caller) {
	a.unlink(w, r, c, c.user.ID)
}

type voiceIdentityRequest struct {
	UID string `json:"uid"`
}

// maxUIDLen bounds a Voice identity typed by hand; a TeamSpeak UID is 28
// characters.
const maxUIDLen = 128

// linkVoiceIdentity links a Voice identity to a User by hand.
func (a *api) linkVoiceIdentity(w http.ResponseWriter, r *http.Request, c *caller) {
	userID, ok := pathID(w, r, "No such User.")
	if !ok {
		return
	}
	var req voiceIdentityRequest
	if !readJSON(w, r, &req, "Send a JSON object with uid.") {
		return
	}
	uid := strings.TrimSpace(req.UID)
	if uid == "" || len(uid) > maxUIDLen {
		writeError(w, http.StatusBadRequest, "Give the Voice identity, such as a TeamSpeak UID.")
		return
	}
	v, err := a.o.Store.LinkVoiceIdentity(r.Context(), userID, uid, time.Now())
	switch {
	case errors.Is(err, store.ErrVoiceIdentityTaken):
		writeError(w, http.StatusConflict, "That Voice identity is linked to another User. Unlink it there first.")
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "No such User.")
		return
	case err != nil:
		internalError(w, r, "link Voice identity", err)
		return
	}
	slog.InfoContext(r.Context(), "Voice identity linked by hand", "user_id", userID, "uid", uid, "by", c.user.ID)
	writeJSON(w, http.StatusCreated, newVoiceIdentityInfo(v))
}

// unlinkVoiceIdentity removes a User's Voice identity by hand.
func (a *api) unlinkVoiceIdentity(w http.ResponseWriter, r *http.Request, c *caller) {
	if userID, ok := pathID(w, r, "No such Voice identity."); ok {
		a.unlink(w, r, c, userID)
	}
}

// unlink removes the Voice identity the path's {vid} names from the User.
func (a *api) unlink(w http.ResponseWriter, r *http.Request, c *caller, userID int64) {
	id, ok := pathInt(w, r, "vid", "No such Voice identity.")
	if !ok {
		return
	}
	err := a.o.Store.UnlinkVoiceIdentity(r.Context(), userID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Voice identity.")
		return
	}
	if err != nil {
		internalError(w, r, "unlink Voice identity", err)
		return
	}
	slog.InfoContext(r.Context(), "Voice identity unlinked", "user_id", userID, "voice_identity", id, "by", c.user.ID)
	w.WriteHeader(http.StatusNoContent)
}
