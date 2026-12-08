package server_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

type resetLinkBody struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func resetPath(userID int64) string { return fmt.Sprintf("/api/v1/users/%d/password-reset", userID) }

func newPassword(token, pw string) string {
	return mustJSON(map[string]string{"token": token, "password": pw})
}

func (h *host) signsIn(name, pw string) bool {
	h.t.Helper()
	return newClient(h.t, h.h).do(http.MethodPost, "/api/v1/session", credentials(name, pw)).Code == http.StatusOK
}

func TestAUserManagerIssuesAOneTimeResetLink(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	carol, carolUser := h.addUser("carol")
	if res := carol.do(http.MethodPost, resetPath(bobUser.ID), ""); res.Code != http.StatusForbidden {
		t.Errorf("carol without manage Users: status = %d, want 403", res.Code)
	}
	h.grant(toUser(h.role("Admin"), carolUser))
	if res := carol.do(http.MethodPost, resetPath(1), ""); res.Code != http.StatusForbidden {
		t.Errorf("an Admin resets the Owner's password: status = %d, want 403", res.Code)
	}
	if res := carol.do(http.MethodPost, resetPath(999), ""); res.Code != http.StatusNotFound {
		t.Errorf("an unknown User: status = %d, want 404", res.Code)
	}

	first := decodeAs[resetLinkBody](t, carol.do(http.MethodPost, resetPath(bobUser.ID), ""))
	res := carol.do(http.MethodPost, resetPath(bobUser.ID), "")
	if res.Code != http.StatusCreated {
		t.Fatalf("issue: status = %d, body %s", res.Code, res.Body)
	}
	link := decodeAs[resetLinkBody](t, res)
	if link.Token == "" || !link.ExpiresAt.After(time.Now()) {
		t.Fatalf("reset link = %+v", link)
	}

	anon := newClient(t, h.h)
	if res := anon.do(http.MethodPost, "/api/v1/password-reset", newPassword(first.Token, "new horse battery")); res.Code != http.StatusNotFound {
		t.Errorf("an earlier link: status = %d, want 404", res.Code)
	}
	if res := anon.do(http.MethodPost, "/api/v1/password-reset", newPassword(link.Token, "short")); res.Code != http.StatusBadRequest {
		t.Errorf("a short password: status = %d, want 400", res.Code)
	}
	res = anon.do(http.MethodPost, "/api/v1/password-reset", newPassword(link.Token, "new horse battery"))
	if res.Code != http.StatusOK {
		t.Fatalf("reset: status = %d, body %s", res.Code, res.Body)
	}
	if s := decodeSession(t, res); s.User.Username != "bob" {
		t.Errorf("signed in as %+v, want bob", s.User)
	}
	if res := anon.do(http.MethodPost, "/api/v1/password-reset", newPassword(link.Token, "another horse")); res.Code != http.StatusNotFound {
		t.Errorf("the link used again: status = %d, want 404", res.Code)
	}

	if res := bob.do(http.MethodGet, "/api/v1/session", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("bob's session from before the reset: status = %d, want 401", res.Code)
	}
	if h.signsIn("bob", "correct horse") {
		t.Error("the old password still works")
	}
	if !h.signsIn("bob", "new horse battery") {
		t.Error("the new password doesn't work")
	}
}

func TestAnOwnerResetsAnotherOwner(t *testing.T) {
	h := newHost(t)
	_, bobUser := h.addUser("bob")
	if res := h.owner.do(http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", bobUser.ID), `{"owner":true}`); res.Code != http.StatusOK {
		t.Fatalf("make bob an Owner: status = %d", res.Code)
	}
	if res := h.owner.do(http.MethodPost, resetPath(bobUser.ID), ""); res.Code != http.StatusCreated {
		t.Errorf("an Owner resets an Owner: status = %d, want 201", res.Code)
	}
}

func TestAUserWithAConfirmedAddressResetsByEmail(t *testing.T) {
	h := newHost(t)
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset/email", `{"login":"bob"}`); res.Code != http.StatusConflict {
		t.Errorf("reset by email without SMTP: status = %d, want 409", res.Code)
	}
	h.setUpSMTP()
	bob, _ := h.addUser("bob")
	h.confirmEmail(bob, "bob@example.org")

	for _, login := range []string{"bob", "BOB@example.org"} {
		before := len(h.mailbox().to("bob@example.org"))
		if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset/email", mustJSON(map[string]string{"login": login})); res.Code != http.StatusAccepted {
			t.Fatalf("reset by email for %s: status = %d, body %s", login, res.Code, res.Body)
		}
		if got := len(h.mailbox().to("bob@example.org")); got != before+1 {
			t.Fatalf("by %s: %d emails sent, want one", login, got-before)
		}
	}
	// Someone unknown is answered the same, so the answer doesn't tell
	// who has an account.
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset/email", `{"login":"nobody@example.org"}`); res.Code != http.StatusAccepted {
		t.Errorf("an unknown address: status = %d, want 202", res.Code)
	}
	// A User without an address gets nothing.
	h.addUser("carol")
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset/email", `{"login":"carol"}`); res.Code != http.StatusAccepted {
		t.Errorf("a User without email: status = %d, want 202", res.Code)
	}

	sent := h.mailbox().to("bob@example.org")
	token := linkToken(t, sent[len(sent)-1].Body, "/reset-password")
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset", newPassword(token, "new horse battery")); res.Code != http.StatusOK {
		t.Fatalf("reset: status = %d, body %s", res.Code, res.Body)
	}
	if !h.signsIn("bob", "new horse battery") {
		t.Error("the new password doesn't work")
	}
}

func TestSignInsThroughAnInviteOrResetAreLogged(t *testing.T) {
	h := newHost(t)
	inv := h.owner.invite(`{}`)
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/invites/accept", acceptInvite(inv.Token, "dave", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("accept: status = %d", res.Code)
	}
	h.wantActivity("dave session.signed_in")

	_, bob := h.addUser("bob")
	link := decodeAs[resetLinkBody](t, h.owner.do(http.MethodPost, resetPath(bob.ID), ""))
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset", newPassword(link.Token, "new horse battery")); res.Code != http.StatusOK {
		t.Fatalf("reset: status = %d", res.Code)
	}
	h.wantActivity("bob session.signed_in", "bob session.signed_in")
}

// A flood of reset requests can't flood a mailbox: each address gets a
// few emails an hour, and the answer stays the same.
func TestResetEmailsToOneAddressAreRateLimited(t *testing.T) {
	h := newHost(t)
	h.setUpSMTP()
	bob, _ := h.addUser("bob")
	h.confirmEmail(bob, "bob@example.org")
	before := len(h.mailbox().to("bob@example.org"))

	for range 6 {
		if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset/email", `{"login":"bob"}`); res.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202 every time", res.Code)
		}
	}

	if got := len(h.mailbox().to("bob@example.org")) - before; got != 3 {
		t.Errorf("%d reset emails sent, want 3 an hour", got)
	}
}

// One client can ask for only so many resets an hour, whoever for.
func TestResetRequestsFromOneClientAreRateLimited(t *testing.T) {
	h := newHost(t)
	h.setUpSMTP()
	var last int
	for i := range 21 {
		last = newClient(t, h.h).do(http.MethodPost, "/api/v1/password-reset/email", mustJSON(map[string]string{"login": fmt.Sprintf("user%d", i)})).Code
		if i < 20 && last != http.StatusAccepted {
			t.Fatalf("request %d: status = %d, want 202", i+1, last)
		}
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("request 21: status = %d, want 429", last)
	}
}
