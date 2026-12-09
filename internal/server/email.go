package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"

	acmail "github.com/AckermannM/acoustic-bot/internal/mail"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// maxEmailLen is the longest address SMTP allows.
const maxEmailLen = 254

// smtpConfig returns the Host's SMTP settings: those an Owner saved, or
// else those the environment pre-fills. saved tells which.
func (a *api) smtpConfig(ctx context.Context) (cfg acmail.Config, saved bool, err error) {
	saved, err = a.o.Store.Setting(ctx, store.SettingSMTP, &cfg)
	if err != nil || saved {
		return cfg, saved, err
	}
	return a.o.SMTP, false, nil
}

// emailEnabled reports whether the Host can send email with links in it:
// it has SMTP settings and knows its own address.
func (a *api) emailEnabled(ctx context.Context) (bool, error) {
	why, err := a.cantEmail(ctx)
	return err == nil && why == "", err
}

// cantEmail says what keeps the Host from sending email with links in
// it, or "" if nothing does.
func (a *api) cantEmail(ctx context.Context) (string, error) {
	cfg, _, err := a.smtpConfig(ctx)
	switch {
	case err != nil:
		return "", err
	case !cfg.Enabled():
		return "SMTP isn't set up", nil
	case a.o.PublicURL == "":
		return "ACOUSTIC_BOT_PUBLIC_URL isn't set", nil
	case a.o.Mail == nil:
		return "this Host has no way to send email", nil
	}
	return "", nil
}

// canEmail reports whether the Host can send email, and otherwise answers
// 409.
func (a *api) canEmail(w http.ResponseWriter, r *http.Request) bool {
	ok, err := a.emailEnabled(r.Context())
	if err != nil {
		internalError(w, r, "read SMTP settings", err)
		return false
	}
	if !ok {
		writeError(w, http.StatusConflict, "This Host can't send email. An Owner sets up SMTP in Host settings.")
	}
	return ok
}

// emailAddress returns the bare address s holds, or answers 400.
func (a *api) emailAddress(w http.ResponseWriter, s string) (string, bool) {
	addr, err := mail.ParseAddress(strings.TrimSpace(s))
	if err != nil || len(addr.Address) > maxEmailLen {
		writeError(w, http.StatusBadRequest, "That isn't an email address.")
		return "", false
	}
	return addr.Address, true
}

// link is the web UI's address of path with token, such as
// https://music.example.org/invite#token. The token is in the fragment, so
// it never reaches a server log or a Referer header.
func (a *api) link(path, token string) string {
	return a.o.PublicURL + path + "#" + token
}

// sendMail sends one email through the Host's SMTP server.
func (a *api) sendMail(ctx context.Context, to, subject, body string) error {
	cfg, _, err := a.smtpConfig(ctx)
	if err != nil {
		return err
	}
	return a.o.Mail.Send(ctx, cfg, acmail.Message{To: to, Subject: subject, Body: body})
}

// emailConfirmationLifetime is how long a link confirming an address
// works.
const emailConfirmationLifetime = 24 * time.Hour

type emailRequest struct {
	Email string `json:"email"`
}

// setEmail sends a confirmation link to the address the caller gives. It
// becomes theirs once they open the link; until then the old one stays.
func (a *api) setEmail(w http.ResponseWriter, r *http.Request, c *caller) {
	var req emailRequest
	if !readJSON(w, r, &req, "Send a JSON object with email.") {
		return
	}
	addr, ok := a.emailAddress(w, req.Email)
	if !ok || !a.canEmail(w, r) {
		return
	}
	now := time.Now()
	token, err := a.o.Store.StartEmailChange(r.Context(), c.user.ID, addr, now, now.Add(emailConfirmationLifetime))
	if errors.Is(err, store.ErrEmailTaken) {
		writeError(w, http.StatusConflict, "Another User has that email address.")
		return
	}
	if err != nil {
		internalError(w, r, "start email change", err)
		return
	}
	body := "Hello " + c.user.Username + ",\n\n" +
		"Open this link within 24 hours to confirm this address for acoustic-bot:\n\n" +
		a.link("/confirm-email", token) + "\n\n" +
		"acoustic-bot uses it only to reset your password and for invites. " +
		"If you didn't ask for this, ignore this email.\n"
	if !a.send(w, r, addr, "Confirm your email address for acoustic-bot", body) {
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// removeEmail forgets the caller's address, confirmed and pending.
func (a *api) removeEmail(w http.ResponseWriter, r *http.Request, c *caller) {
	if err := a.o.Store.RemoveEmail(r.Context(), c.user.ID); err != nil {
		internalError(w, r, "remove email", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type tokenRequest struct {
	Token string `json:"token"`
}

// confirmEmail makes the address a confirmation link was sent to its
// User's. It is public: the link may be opened in a browser that isn't
// signed in.
func (a *api) confirmEmail(w http.ResponseWriter, r *http.Request, _ *caller) {
	var req tokenRequest
	if !readJSON(w, r, &req, "Send a JSON object with token.") {
		return
	}
	u, err := a.o.Store.ConfirmEmail(r.Context(), req.Token, time.Now())
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "This link is wrong, used or expired. Set your email address again to get a new one.")
		return
	case errors.Is(err, store.ErrEmailTaken):
		writeError(w, http.StatusConflict, "Another User confirmed this address first.")
		return
	case err != nil:
		internalError(w, r, "confirm email", err)
		return
	}
	slog.InfoContext(r.Context(), "email confirmed", "user_id", u.ID)
	w.WriteHeader(http.StatusNoContent)
}

// send sends one email, or answers 502 and reports false.
func (a *api) send(w http.ResponseWriter, r *http.Request, to, subject, body string) bool {
	if err := a.sendMail(r.Context(), to, subject, body); err != nil {
		slog.WarnContext(r.Context(), "send email", "err", err)
		writeError(w, http.StatusBadGateway, "The Host couldn't send the email. An Owner can check SMTP in Host settings.")
		return false
	}
	return true
}
