package server_test

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

type inviteBody struct {
	ID        int64     `json:"id"`
	Token     string    `json:"token"`
	Email     *string   `json:"email"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (c *client) invite(body string) inviteBody {
	c.t.Helper()
	res := c.do(http.MethodPost, "/api/v1/invites", body)
	if res.Code != http.StatusCreated {
		c.t.Fatalf("invite %s: status = %d, body %s", body, res.Code, res.Body)
	}
	return decodeAs[inviteBody](c.t, res)
}

func (c *client) invites() []inviteBody {
	c.t.Helper()
	res := c.do(http.MethodGet, "/api/v1/invites", "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("list invites: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[[]inviteBody](c.t, res)
}

func acceptInvite(token, username, pw string) string {
	return mustJSON(map[string]string{"token": token, "username": username, "password": pw})
}

func TestAnInviteLinkLetsSomeoneCreateTheirOwnAccountOnce(t *testing.T) {
	h := newHost(t)
	bob, _ := h.addUser("bob")
	if res := bob.do(http.MethodPost, "/api/v1/invites", `{}`); res.Code != http.StatusForbidden {
		t.Errorf("bob without manage Users invites: status = %d, want 403", res.Code)
	}

	inv := h.owner.invite(`{}`)
	if inv.Token == "" || inv.Email != nil || !inv.ExpiresAt.After(time.Now()) {
		t.Fatalf("invite = %+v, want a link invite", inv)
	}
	if got := h.owner.invites(); len(got) != 1 || got[0].ID != inv.ID || got[0].Token != "" {
		t.Errorf("pending invites = %+v, want the one, without its token", got)
	}

	dave := newClient(t, h.h)
	if res := dave.do(http.MethodPost, "/api/v1/invites/accept", acceptInvite(inv.Token, "dave", "short")); res.Code != http.StatusBadRequest {
		t.Errorf("a short password: status = %d, want 400", res.Code)
	}
	if res := dave.do(http.MethodPost, "/api/v1/invites/accept", acceptInvite(inv.Token, "BOB", "correct horse")); res.Code != http.StatusConflict {
		t.Errorf("a taken username: status = %d, want 409", res.Code)
	}
	res := dave.do(http.MethodPost, "/api/v1/invites/accept", acceptInvite(inv.Token, "dave", "correct horse"))
	if res.Code != http.StatusCreated {
		t.Fatalf("accept: status = %d, body %s", res.Code, res.Body)
	}
	s := decodeSession(t, res)
	if s.User.Username != "dave" || s.User.Owner || len(s.Permissions) != 0 {
		t.Errorf("session = %+v, want dave, no Owner, no Permissions", s)
	}
	if res := dave.do(http.MethodGet, "/api/v1/session", ""); res.Code != http.StatusOK {
		t.Errorf("dave isn't signed in: status = %d", res.Code)
	}

	again := newClient(t, h.h)
	if res := again.do(http.MethodPost, "/api/v1/invites/accept", acceptInvite(inv.Token, "erin", "correct horse")); res.Code != http.StatusNotFound {
		t.Errorf("a used invite: status = %d, want 404", res.Code)
	}
	if got := h.owner.invites(); len(got) != 0 {
		t.Errorf("pending invites after use = %+v, want none", got)
	}
}

// linkToken returns the token of the link to path in an email body, such
// as https://music.example.org/invite#token.
func linkToken(t *testing.T, body, path string) string {
	t.Helper()
	prefix := "https://music.example.org" + path + "#"
	i := strings.Index(body, prefix)
	if i < 0 {
		t.Fatalf("no link to %s in %q", path, body)
	}
	return strings.Fields(body[i+len(prefix):])[0]
}

func sessionEmail(t *testing.T, c *client) (email, pending any) {
	t.Helper()
	res := c.do(http.MethodGet, "/api/v1/session", "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET /session: status = %d", res.Code)
	}
	s := decode(t, res)
	return s["email"], s["pendingEmail"]
}

func TestAnInviteByEmailNeedsSMTPAndConfirmsTheAddress(t *testing.T) {
	h := newHost(t)
	if res := h.owner.do(http.MethodPost, "/api/v1/invites", `{"email":"dave@example.org"}`); res.Code != http.StatusConflict {
		t.Errorf("invite by email without SMTP: status = %d, want 409", res.Code)
	}
	h.setUpSMTP()
	if res := h.owner.do(http.MethodPost, "/api/v1/invites", `{"email":"not an address"}`); res.Code != http.StatusBadRequest {
		t.Errorf("invite a non-address: status = %d, want 400", res.Code)
	}

	inv := h.owner.invite(`{"email":"Dave <dave@example.org>"}`)
	if inv.Token != "" || inv.Email == nil || *inv.Email != "dave@example.org" {
		t.Errorf("invite = %+v, want one to dave@example.org without its token", inv)
	}
	sent := h.mailbox().to("dave@example.org")
	if len(sent) != 1 {
		t.Fatalf("sent to dave: %+v, want one invite", sent)
	}
	token := linkToken(t, sent[0].Body, "/invite")

	dave := newClient(t, h.h)
	if res := dave.do(http.MethodPost, "/api/v1/invites/accept", acceptInvite(token, "dave", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("accept: status = %d, body %s", res.Code, res.Body)
	}
	if email, pending := sessionEmail(t, dave); email != "dave@example.org" || pending != nil {
		t.Errorf("dave's email = %v (pending %v), want dave@example.org confirmed", email, pending)
	}
}

func TestAnInviteThatCantBeSentIsNotKept(t *testing.T) {
	h := newHost(t)
	h.setUpSMTP()
	h.mailbox().fail(errors.New("421 try later"))

	if res := h.owner.do(http.MethodPost, "/api/v1/invites", `{"email":"dave@example.org"}`); res.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", res.Code)
	}
	if got := h.owner.invites(); len(got) != 0 {
		t.Errorf("pending invites = %+v, want none", got)
	}
}

func TestARevokedInviteNoLongerWorks(t *testing.T) {
	h := newHost(t)
	inv := h.owner.invite(`{}`)

	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/invites/%d", inv.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("revoke: status = %d", res.Code)
	}
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/invites/%d", inv.ID), ""); res.Code != http.StatusNotFound {
		t.Errorf("revoke again: status = %d, want 404", res.Code)
	}
	dave := newClient(t, h.h)
	if res := dave.do(http.MethodPost, "/api/v1/invites/accept", acceptInvite(inv.Token, "dave", "correct horse")); res.Code != http.StatusNotFound {
		t.Errorf("a revoked invite: status = %d, want 404", res.Code)
	}
}
