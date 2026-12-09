package server

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

const (
	// issuedResetLifetime is how long a reset link issued by a User
	// manager works: long enough to pass it on by hand.
	issuedResetLifetime = 24 * time.Hour
	// sentResetLifetime is how long a reset link sent by email or chat
	// works.
	sentResetLifetime = time.Hour
)

type resetLink struct {
	// Token goes after the web UI's /reset-password#.
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// issuePasswordReset issues a one-time reset link for a User, to be
// passed on by hand. Only an Owner may issue one for an Owner: the link
// signs in as them.
func (a *api) issuePasswordReset(w http.ResponseWriter, r *http.Request, c *caller) {
	u, ok := a.loadUser(w, r)
	if !ok {
		return
	}
	if u.Owner && !c.user.Owner {
		writeError(w, http.StatusForbidden, "Only an Owner can reset an Owner's password.")
		return
	}
	now := time.Now()
	expires := now.Add(issuedResetLifetime)
	token, err := a.o.Store.CreatePasswordReset(r.Context(), u.ID, store.ResetIssued, now, expires)
	if err != nil {
		internalError(w, r, "issue password reset", err)
		return
	}
	slog.InfoContext(r.Context(), "password reset link issued", "user_id", u.ID, "by", c.user.ID)
	writeJSON(w, http.StatusCreated, resetLink{Token: token, ExpiresAt: time.Unix(expires.Unix(), 0)})
}

type resetRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

// resetPassword sets a new password with a reset link's token, ends the
// User's other sessions and signs them in.
func (a *api) resetPassword(w http.ResponseWriter, r *http.Request, _ *caller) {
	var req resetRequest
	if !readJSON(w, r, &req, "Send a JSON object with token and password.") {
		return
	}
	hash, ok := newPassword(w, r, req.Password)
	if !ok {
		return
	}
	// Links sent by email wait while password reset by email is off, and
	// work again if it is switched back on before they expire.
	byEmail, err := a.features.On(r.Context(), feature.PasswordReset)
	if err != nil {
		internalError(w, r, "read Feature switch", err)
		return
	}
	var refused []store.ResetKind
	if !byEmail {
		refused = append(refused, store.ResetByEmail)
	}
	u, err := a.o.Store.ResetPassword(r.Context(), req.Token, hash, time.Now(), refused...)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "This reset link is wrong, used or expired. Ask for a new one.")
		return
	}
	if errors.Is(err, store.ErrResetRefused) {
		writeError(w, http.StatusConflict, feature.Get(feature.PasswordReset).Reason())
		return
	}
	if err != nil {
		internalError(w, r, "reset password", err)
		return
	}
	slog.InfoContext(r.Context(), "password reset", "user_id", u.ID)
	if a.startSession(w, r, u, http.StatusOK) {
		a.record(r, u, activity.SignedIn, "", "")
	}
}

type emailResetRequest struct {
	// Login is a username or a confirmed email address.
	Login string `json:"login"`
}

// emailPasswordReset sends a reset link to the confirmed address of the
// User a username or address names. It answers the same whether or not
// there is such a User, so it can't be used to find out who has an
// account. Each client may ask a few times an hour, and each User gets
// a few emails an hour, so it can't be used to flood a mailbox.
func (a *api) emailPasswordReset(w http.ResponseWriter, r *http.Request, _ *caller) {
	var req emailResetRequest
	if !readJSON(w, r, &req, "Send a JSON object with login: a username or email address.") {
		return
	}
	if !a.featureOn(w, r, feature.PasswordReset) || !a.canEmail(w, r) {
		return
	}
	if !a.resetsPerClient.allow(clientIP(r), time.Now()) {
		writeError(w, http.StatusTooManyRequests, "Too many reset requests from here. Try again in an hour.")
		return
	}
	login := strings.TrimSpace(req.Login)
	var (
		u   store.User
		err error
	)
	if strings.Contains(login, "@") {
		u, err = a.o.Store.UserByEmail(r.Context(), login)
	} else {
		u, err = a.o.Store.UserByUsername(r.Context(), login)
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		internalError(w, r, "look up User", err)
		return
	}
	if err == nil && a.resetsPerUser.allow(strconv.FormatInt(u.ID, 10), time.Now()) {
		a.sendResetEmail(r, u)
	}
	w.WriteHeader(http.StatusAccepted)
}

// sendResetEmail sends u a reset link if they have a confirmed address.
// A failure is only logged: the answer mustn't differ.
func (a *api) sendResetEmail(r *http.Request, u store.User) {
	ctx := r.Context()
	now := time.Now()
	e, err := a.o.Store.UserEmail(ctx, u.ID, now)
	if err != nil || e.Address == "" {
		if err != nil {
			slog.ErrorContext(ctx, "look up email", "err", err)
		}
		return
	}
	token, err := a.o.Store.CreatePasswordReset(ctx, u.ID, store.ResetByEmail, now, now.Add(sentResetLifetime))
	if err != nil {
		slog.ErrorContext(ctx, "issue password reset", "err", err)
		return
	}
	body := fmt.Sprintf("Hello %s,\n\n"+
		"Someone asked to reset your acoustic-bot password. Open this link within an hour to choose a new one:\n\n"+
		"%s\n\nIf it wasn't you, ignore this email: your password stays as it is.\n",
		u.Username, a.link("/reset-password", token))
	if err := a.sendMail(ctx, e.Address, "Reset your acoustic-bot password", body); err != nil {
		slog.WarnContext(ctx, "send password reset email", "user_id", u.ID, "err", err)
		return
	}
	slog.InfoContext(ctx, "password reset link sent by email", "user_id", u.ID)
}
