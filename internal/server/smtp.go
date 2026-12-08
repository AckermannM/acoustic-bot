package server

import (
	"log/slog"
	"net/http"
	"strings"

	acmail "github.com/AckermannM/acoustic-bot/internal/mail"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// smtpInfo is the SMTP settings as the API shows them: never the
// password, only whether there is one.
type smtpInfo struct {
	Host        string          `json:"host"`
	Port        int             `json:"port"`
	Security    acmail.Security `json:"security"`
	Username    string          `json:"username"`
	PasswordSet bool            `json:"passwordSet"`
	From        string          `json:"from"`
	// Saved is set when an Owner saved these settings, unset when they
	// come from the environment or there are none.
	Saved bool `json:"saved"`
}

func (a *api) getSMTP(w http.ResponseWriter, r *http.Request, _ *caller) {
	cfg, saved, err := a.smtpConfig(r.Context())
	if err != nil {
		internalError(w, r, "read SMTP settings", err)
		return
	}
	writeJSON(w, http.StatusOK, smtpInfo{
		Host: cfg.Host, Port: cfg.Port, Security: cfg.Security, Username: cfg.Username,
		PasswordSet: cfg.Password != "", From: cfg.From, Saved: saved,
	})
}

type smtpRequest struct {
	Host     string          `json:"host"`
	Port     int             `json:"port"`
	Security acmail.Security `json:"security"`
	Username string          `json:"username"`
	// Password nil keeps the current one.
	Password *string `json:"password"`
	From     string  `json:"from"`
}

// putSMTP saves the Host's SMTP settings.
func (a *api) putSMTP(w http.ResponseWriter, r *http.Request, c *caller) {
	var req smtpRequest
	if !readJSON(w, r, &req, "Send a JSON object with host, port, security, username, password and from.") {
		return
	}
	cfg := acmail.Config{
		Host: strings.TrimSpace(req.Host), Port: req.Port, Security: req.Security,
		Username: req.Username, From: strings.TrimSpace(req.From),
	}
	if req.Password != nil {
		cfg.Password = *req.Password
	} else {
		cur, _, err := a.smtpConfig(r.Context())
		if err != nil {
			internalError(w, r, "read SMTP settings", err)
			return
		}
		cfg.Password = cur.Password
	}
	if err := cfg.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "Check the SMTP settings: "+strings.ReplaceAll(err.Error(), "\n", "; ")+".")
		return
	}
	if err := a.o.Store.SetSetting(r.Context(), store.SettingSMTP, cfg); err != nil {
		internalError(w, r, "save SMTP settings", err)
		return
	}
	slog.InfoContext(r.Context(), "SMTP settings saved", "host", cfg.Host, "by", c.user.ID)
	a.getSMTP(w, r, c)
}

// deleteSMTP forgets the saved SMTP settings, falling back to the
// environment's, if any.
func (a *api) deleteSMTP(w http.ResponseWriter, r *http.Request, c *caller) {
	if err := a.o.Store.DeleteSetting(r.Context(), store.SettingSMTP); err != nil {
		internalError(w, r, "remove SMTP settings", err)
		return
	}
	slog.InfoContext(r.Context(), "SMTP settings removed", "by", c.user.ID)
	w.WriteHeader(http.StatusNoContent)
}

type testMailRequest struct {
	To string `json:"to"`
}

// testSMTP sends a test mail with the current settings and, if it fails,
// says why: only an Owner sees this, and they need the SMTP server's
// answer to fix the settings.
func (a *api) testSMTP(w http.ResponseWriter, r *http.Request, _ *caller) {
	var req testMailRequest
	if !readJSON(w, r, &req, "Send a JSON object with to.") {
		return
	}
	to, ok := a.emailAddress(w, req.To)
	if !ok {
		return
	}
	cfg, _, err := a.smtpConfig(r.Context())
	if err != nil {
		internalError(w, r, "read SMTP settings", err)
		return
	}
	if !cfg.Enabled() || a.o.Mail == nil {
		writeError(w, http.StatusConflict, "Set up SMTP first.")
		return
	}
	err = a.o.Mail.Send(r.Context(), cfg, acmail.Message{
		To:      to,
		Subject: "acoustic-bot test mail",
		Body:    "This is a test mail from acoustic-bot. Its SMTP settings work.\n",
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "The test mail wasn't sent. "+acmail.Explain(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
