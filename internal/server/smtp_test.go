package server_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/mail"
	"github.com/AckermannM/acoustic-bot/internal/server"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// mailbox stands in for the SMTP server: it keeps what is sent.
type mailbox struct {
	mu   sync.Mutex
	sent []sentMail
	// err, if set, is what sending returns.
	err error
}

type sentMail struct {
	cfg mail.Config
	mail.Message
}

func (m *mailbox) Send(_ context.Context, cfg mail.Config, msg mail.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.sent = append(m.sent, sentMail{cfg, msg})
	return nil
}

// to returns what was sent to addr, oldest first.
func (m *mailbox) to(addr string) []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []sentMail
	for _, s := range m.sent {
		if s.To == addr {
			out = append(out, s)
		}
	}
	return out
}

func (m *mailbox) fail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
}

func (h *host) mailbox() *mailbox { return h.o.Mail.(*mailbox) }

// newHostWith is newHost with its options changed by edit.
func newHostWith(t *testing.T, edit func(*server.Options)) *host {
	t.Helper()
	db := openStore(t)
	o := options(t, db)
	edit(&o)
	h := startHost(t, db, &voicetest.Platform{Channels: []voice.Channel{{ID: "1", Name: "Music", Path: "Music"}}}, o, nil)
	if res := h.owner.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	return h
}

type smtpBody struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Security    string `json:"security"`
	Username    string `json:"username"`
	PasswordSet bool   `json:"passwordSet"`
	From        string `json:"from"`
	Saved       bool   `json:"saved"`
}

func (c *client) smtp() smtpBody {
	c.t.Helper()
	res := c.do(http.MethodGet, "/api/v1/settings/smtp", "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("GET SMTP: status = %d, body %s", res.Code, res.Body)
	}
	if strings.Contains(res.Body.String(), "s3cret") {
		c.t.Errorf("the SMTP password was shown: %s", res.Body)
	}
	return decodeAs[smtpBody](c.t, res)
}

func emailEnabled(t *testing.T, c *client) bool {
	t.Helper()
	res := c.do(http.MethodGet, "/api/v1/about", "")
	return decode(t, res)["emailEnabled"] == true
}

const smtpJSON = `{"host":"smtp.example.org","port":465,"security":"tls","username":"bot","password":"s3cret","from":"acoustic-bot <bot@example.org>"}`

// setUpSMTP has the Owner save working SMTP settings.
func (h *host) setUpSMTP() {
	h.t.Helper()
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/smtp", smtpJSON); res.Code != http.StatusOK {
		h.t.Fatalf("save SMTP: status = %d, body %s", res.Code, res.Body)
	}
}

func TestAnOwnerSetsUpSMTPAndSendsATestMail(t *testing.T) {
	h := newHost(t)
	admin, adminUser := h.addUser("bob")
	h.grant(toUser(h.role("Admin"), adminUser))
	if res := admin.do(http.MethodPut, "/api/v1/settings/smtp", smtpJSON); res.Code != http.StatusForbidden {
		t.Errorf("an Admin who isn't an Owner saves SMTP: status = %d, want 403", res.Code)
	}
	if got := h.owner.smtp(); got.Host != "" || got.Saved {
		t.Errorf("SMTP on a fresh Host = %+v, want none", got)
	}
	if emailEnabled(t, h.owner) {
		t.Error("email is on without SMTP")
	}

	h.setUpSMTP()
	want := smtpBody{Host: "smtp.example.org", Port: 465, Security: "tls", Username: "bot", PasswordSet: true, From: "acoustic-bot <bot@example.org>", Saved: true}
	if got := h.owner.smtp(); got != want {
		t.Errorf("SMTP = %+v, want %+v", got, want)
	}
	if !emailEnabled(t, newClient(t, h.h)) {
		t.Error("email is off with SMTP set up")
	}

	// Saving without a password keeps the one saved.
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/smtp", strings.Replace(smtpJSON, `"password":"s3cret",`, "", 1)); res.Code != http.StatusOK {
		t.Fatalf("save without password: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPost, "/api/v1/settings/smtp/test", `{"to":"alice@example.org"}`); res.Code != http.StatusNoContent {
		t.Fatalf("test mail: status = %d, body %s", res.Code, res.Body)
	}
	sent := h.mailbox().to("alice@example.org")
	if len(sent) != 1 {
		t.Fatalf("sent to alice: %+v, want one test mail", sent)
	}
	if sent[0].cfg.Password != "s3cret" || sent[0].cfg.Host != "smtp.example.org" || sent[0].cfg.Security != mail.ImplicitTLS {
		t.Errorf("sent with %+v, want the saved settings", sent[0].cfg)
	}

	for _, bad := range []string{
		strings.Replace(smtpJSON, `"tls"`, `"none"`, 1),
		strings.Replace(smtpJSON, `465`, `0`, 1),
		strings.Replace(smtpJSON, `acoustic-bot <bot@example.org>`, `nobody`, 1),
	} {
		if res := h.owner.do(http.MethodPut, "/api/v1/settings/smtp", bad); res.Code != http.StatusBadRequest {
			t.Errorf("save %s: status = %d, want 400", bad, res.Code)
		}
	}

	if res := h.owner.do(http.MethodDelete, "/api/v1/settings/smtp", ""); res.Code != http.StatusNoContent {
		t.Fatalf("remove SMTP: status = %d", res.Code)
	}
	if emailEnabled(t, h.owner) {
		t.Error("email is on after SMTP was removed")
	}
}

func TestAFailingTestMailSaysWhy(t *testing.T) {
	h := newHost(t)
	h.setUpSMTP()
	h.mailbox().fail(errors.New("535 authentication failed"))

	res := h.owner.do(http.MethodPost, "/api/v1/settings/smtp/test", `{"to":"alice@example.org"}`)
	if res.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", res.Code)
	}
	if msg, _ := decode(t, res)["error"].(string); !strings.Contains(msg, "535 authentication failed") {
		t.Errorf("error = %q, want the SMTP server's answer", msg)
	}
}

func TestAFailingTestMailSaysWhyInWords(t *testing.T) {
	h := newHost(t)
	h.setUpSMTP()
	h.mailbox().fail(&net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "smtp.example.invalid", IsNotFound: true}})

	res := h.owner.do(http.MethodPost, "/api/v1/settings/smtp/test", `{"to":"alice@example.org"}`)
	msg, _ := decode(t, res)["error"].(string)
	for _, want := range []string{"wasn't found", "lookup smtp.example.invalid"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error = %q, want it to hold %q", msg, want)
		}
	}
}

func TestSMTPIsPrefilledFromTheEnvironment(t *testing.T) {
	h := newHostWith(t, func(o *server.Options) {
		o.SMTP = mail.Config{Host: "smtp.env.example", Port: 587, Security: mail.STARTTLS, Username: "env", Password: "s3cret", From: "bot@env.example"}
	})

	got := h.owner.smtp()
	if got.Host != "smtp.env.example" || got.Port != 587 || got.Security != "starttls" || !got.PasswordSet || got.Saved {
		t.Errorf("SMTP = %+v, want the environment's, not saved", got)
	}
	if !emailEnabled(t, h.owner) {
		t.Error("email is off with SMTP from the environment")
	}
}

func TestEmailIsOffWithoutThePublicURL(t *testing.T) {
	h := newHostWith(t, func(o *server.Options) { o.PublicURL = "" })
	h.setUpSMTP()

	if emailEnabled(t, h.owner) {
		t.Error("email is on, but links in it couldn't be built")
	}
	// A test mail has no link in it, so it still works.
	if res := h.owner.do(http.MethodPost, "/api/v1/settings/smtp/test", `{"to":"alice@example.org"}`); res.Code != http.StatusNoContent {
		t.Errorf("test mail: status = %d, body %s", res.Code, res.Body)
	}
}
