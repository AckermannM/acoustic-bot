package server_test

import (
	"net/http"
	"testing"
)

// confirmEmail sets c's email to addr and opens the confirmation link sent
// to it, from a browser that isn't signed in.
func (h *host) confirmEmail(c *client, addr string) {
	h.t.Helper()
	if res := c.do(http.MethodPut, "/api/v1/session/email", mustJSON(map[string]string{"email": addr})); res.Code != http.StatusAccepted {
		h.t.Fatalf("set email: status = %d, body %s", res.Code, res.Body)
	}
	sent := h.mailbox().to(addr)
	token := linkToken(h.t, sent[len(sent)-1].Body, "/confirm-email")
	if res := newClient(h.t, h.h).do(http.MethodPost, "/api/v1/email/confirm", mustJSON(map[string]string{"token": token})); res.Code != http.StatusNoContent {
		h.t.Fatalf("confirm: status = %d, body %s", res.Code, res.Body)
	}
}

func TestAUsersEmailIsUsedOnlyOnceConfirmed(t *testing.T) {
	h := newHost(t)
	bob, _ := h.addUser("bob")
	if res := bob.do(http.MethodPut, "/api/v1/session/email", `{"email":"bob@example.org"}`); res.Code != http.StatusConflict {
		t.Errorf("set email without SMTP: status = %d, want 409", res.Code)
	}
	h.setUpSMTP()

	if res := bob.do(http.MethodPut, "/api/v1/session/email", `{"email":"bob"}`); res.Code != http.StatusBadRequest {
		t.Errorf("set a non-address: status = %d, want 400", res.Code)
	}
	if res := bob.do(http.MethodPut, "/api/v1/session/email", `{"email":"bob@example.org"}`); res.Code != http.StatusAccepted {
		t.Fatalf("set email: status = %d, body %s", res.Code, res.Body)
	}
	if email, pending := sessionEmail(t, bob); email != nil || pending != "bob@example.org" {
		t.Errorf("email = %v, pending %v; want only pending bob@example.org", email, pending)
	}
	sent := h.mailbox().to("bob@example.org")
	if len(sent) != 1 {
		t.Fatalf("sent to bob: %+v, want one confirmation", sent)
	}
	token := linkToken(t, sent[0].Body, "/confirm-email")

	// An unconfirmed address can't be used to reset a password.
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset/email", `{"login":"bob@example.org"}`); res.Code != http.StatusAccepted {
		t.Errorf("reset by email: status = %d, want 202", res.Code)
	}
	if got := h.mailbox().to("bob@example.org"); len(got) != 1 {
		t.Errorf("a reset went to an unconfirmed address: %+v", got[1:])
	}

	anon := newClient(t, h.h)
	if res := anon.do(http.MethodPost, "/api/v1/email/confirm", `{"token":"wrong"}`); res.Code != http.StatusNotFound {
		t.Errorf("a wrong token: status = %d, want 404", res.Code)
	}
	if res := anon.do(http.MethodPost, "/api/v1/email/confirm", mustJSON(map[string]string{"token": token})); res.Code != http.StatusNoContent {
		t.Fatalf("confirm: status = %d, body %s", res.Code, res.Body)
	}
	if res := anon.do(http.MethodPost, "/api/v1/email/confirm", mustJSON(map[string]string{"token": token})); res.Code != http.StatusNotFound {
		t.Errorf("confirm twice: status = %d, want 404", res.Code)
	}
	if email, pending := sessionEmail(t, bob); email != "bob@example.org" || pending != nil {
		t.Errorf("email = %v, pending %v; want bob@example.org confirmed", email, pending)
	}

	// No other User can take a confirmed address.
	carol, _ := h.addUser("carol")
	if res := carol.do(http.MethodPut, "/api/v1/session/email", `{"email":"BOB@example.org"}`); res.Code != http.StatusConflict {
		t.Errorf("carol takes bob's address: status = %d, want 409", res.Code)
	}

	if res := bob.do(http.MethodDelete, "/api/v1/session/email", ""); res.Code != http.StatusNoContent {
		t.Fatalf("remove email: status = %d", res.Code)
	}
	if email, pending := sessionEmail(t, bob); email != nil || pending != nil {
		t.Errorf("after removal: email = %v, pending %v; want none", email, pending)
	}
}
