package server

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// inviteLifetime is how long an invite works.
const inviteLifetime = 7 * 24 * time.Hour

// inviteInfo is an invite as the API shows it. Token is set only in the
// answer that creates a link invite.
type inviteInfo struct {
	ID        int64     `json:"id"`
	Token     string    `json:"token,omitempty"`
	Email     *string   `json:"email"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func newInviteInfo(in store.Invite) inviteInfo {
	info := inviteInfo{ID: in.ID, CreatedAt: in.CreatedAt, ExpiresAt: in.ExpiresAt}
	if in.Email != "" {
		info.Email = &in.Email
	}
	return info
}

type inviteRequest struct {
	// Email, if set, is where the invite is sent; otherwise the answer
	// carries a link to pass on.
	Email string `json:"email"`
}

// createInvite issues an invite by link, or by email when the Host can
// send email.
func (a *api) createInvite(w http.ResponseWriter, r *http.Request, c *caller) {
	var req inviteRequest
	if !readJSON(w, r, &req, "Send a JSON object, with email to invite by email.") {
		return
	}
	var email string
	if req.Email != "" {
		var ok bool
		if email, ok = a.emailAddress(w, req.Email); !ok {
			return
		}
		if !a.canEmail(w, r) {
			return
		}
	}
	now := time.Now()
	in, token, err := a.o.Store.CreateInvite(r.Context(), email, c.user.ID, now, now.Add(inviteLifetime))
	if err != nil {
		internalError(w, r, "create invite", err)
		return
	}
	info := newInviteInfo(in)
	if email == "" {
		info.Token = token
	} else {
		body := c.user.Username + " invites you to acoustic-bot, a music bot for your voice server.\n\n" +
			"Open this link within 7 days to choose a username and password:\n\n" +
			a.link("/invite", token) + "\n"
		if !a.send(w, r, email, "You're invited to acoustic-bot", body) {
			_ = a.o.Store.DeleteInvite(r.Context(), in.ID)
			return
		}
	}
	slog.InfoContext(r.Context(), "invite created", "invite", in.ID, "by_email", email != "", "by", c.user.ID)
	writeJSON(w, http.StatusCreated, info)
}

func (a *api) listInvites(w http.ResponseWriter, r *http.Request, _ *caller) {
	all, err := a.o.Store.Invites(r.Context(), time.Now())
	if err != nil {
		internalError(w, r, "list invites", err)
		return
	}
	out := make([]inviteInfo, 0, len(all))
	for _, in := range all {
		out = append(out, newInviteInfo(in))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) deleteInvite(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "No such invite.")
	if !ok {
		return
	}
	err := a.o.Store.DeleteInvite(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such invite.")
		return
	}
	if err != nil {
		internalError(w, r, "revoke invite", err)
		return
	}
	slog.InfoContext(r.Context(), "invite revoked", "invite", id, "by", c.user.ID)
	w.WriteHeader(http.StatusNoContent)
}

type acceptRequest struct {
	Token    string `json:"token"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// acceptInvite creates a User from an invite and signs them in.
func (a *api) acceptInvite(w http.ResponseWriter, r *http.Request, _ *caller) {
	var req acceptRequest
	if !readJSON(w, r, &req, "Send a JSON object with token, username and password.") {
		return
	}
	hash, ok := newCredentials(w, r, credentials{Username: req.Username, Password: req.Password})
	if !ok {
		return
	}
	u, err := a.o.Store.AcceptInvite(r.Context(), req.Token, req.Username, hash, time.Now())
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "This invite is wrong, used or expired. Ask for a new one.")
		return
	case errors.Is(err, store.ErrUsernameTaken):
		writeError(w, http.StatusConflict, "Another User has that username.")
		return
	case err != nil:
		internalError(w, r, "accept invite", err)
		return
	}
	slog.InfoContext(r.Context(), "User created from an invite", "user_id", u.ID)
	if a.startSession(w, r, u, http.StatusCreated) {
		a.record(r, u, activity.SignedIn, "", "")
	}
}
