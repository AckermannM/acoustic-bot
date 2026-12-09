package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/password"
	"github.com/AckermannM/acoustic-bot/internal/server"
)

const sessionCookie = "acoustic_session"

// client is a browser in miniature: it keeps the session cookie. With a
// bearer token it is a Companion App instead, which sends the token on
// every request.
type client struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
	bearer string
}

func newClient(t *testing.T, h http.Handler) *client { return &client{t: t, h: h} }

func (c *client) do(method, target, body string, header ...string) *httptest.ResponseRecorder {
	c.t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequestWithContext(c.t.Context(), method, target, nil)
	} else {
		r = httptest.NewRequestWithContext(c.t.Context(), method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	if c.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	for _, ck := range rec.Result().Cookies() {
		if ck.Name != sessionCookie {
			continue
		}
		if ck.MaxAge < 0 || ck.Value == "" {
			c.cookie = nil
		} else {
			c.cookie = ck
		}
	}
	return rec
}

type sessionBody struct {
	User struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		Owner    bool   `json:"owner"`
	} `json:"user"`
	Permissions []string `json:"permissions"`
}

func decodeSession(t *testing.T, res *httptest.ResponseRecorder) sessionBody {
	t.Helper()
	var s sessionBody
	if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func credentials(username, pw string) string {
	b, _ := json.Marshal(map[string]string{"username": username, "password": pw})
	return string(b)
}

func setupRequired(t *testing.T, c *client) bool {
	t.Helper()
	res := c.do(http.MethodGet, "/api/v1/setup", "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET /setup: status = %d", res.Code)
	}
	return decode(t, res)["required"] == true
}

func TestTheFirstSignUpBecomesAnOwnerAndIsSignedIn(t *testing.T) {
	c := newClient(t, newServer(t))
	if !setupRequired(t, c) {
		t.Fatal("a fresh Host doesn't ask for setup")
	}

	res := c.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse"))
	if res.Code != http.StatusCreated {
		t.Fatalf("POST /setup: status = %d, body %s", res.Code, res.Body)
	}
	got := decodeSession(t, res)
	if got.User.Username != "alice" || !got.User.Owner {
		t.Errorf("user = %+v, want Owner alice", got.User)
	}
	if len(got.Permissions) != len(access.Catalogue()) {
		t.Errorf("Owner holds %d Permissions, want all %d", len(got.Permissions), len(access.Catalogue()))
	}
	if c.cookie == nil {
		t.Fatal("setup didn't sign the Owner in")
	}

	res = c.do(http.MethodGet, "/api/v1/session", "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET /session: status = %d", res.Code)
	}
	if s := decodeSession(t, res); s.User.ID != got.User.ID || !s.User.Owner {
		t.Errorf("session user = %+v, want %+v", s.User, got.User)
	}
}

func TestTheSessionCookieIsHiddenFromScriptsAndOtherSites(t *testing.T) {
	c := newClient(t, newServer(t))
	res := c.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse"),
		"X-Forwarded-Proto", "https")
	if res.Code != http.StatusCreated {
		t.Fatalf("status = %d", res.Code)
	}
	ck := c.cookie
	if !ck.HttpOnly || ck.SameSite != http.SameSiteStrictMode || !ck.Secure {
		t.Errorf("cookie = %+v, want HttpOnly, SameSite=Strict and Secure behind HTTPS", ck)
	}
}

func TestThereIsNoOpenSignUpAfterSetup(t *testing.T) {
	h := newServer(t)
	if res := newClient(t, h).do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("first setup: status = %d", res.Code)
	}

	mallory := newClient(t, h)
	if setupRequired(t, mallory) {
		t.Error("the Host still asks for setup after its first User")
	}
	res := mallory.do(http.MethodPost, "/api/v1/setup", credentials("mallory", "correct horse"))
	if res.Code != http.StatusConflict {
		t.Errorf("second setup: status = %d, want 409", res.Code)
	}
	if mallory.cookie != nil {
		t.Error("a refused setup signed someone in")
	}
	if res := mallory.do(http.MethodPost, "/api/v1/session", credentials("mallory", "correct horse")); res.Code != http.StatusUnauthorized {
		t.Errorf("mallory signs in after a refused setup: status = %d", res.Code)
	}
}

func TestSetupRefusesUnusableCredentials(t *testing.T) {
	for name, body := range map[string]string{
		"short password":    credentials("alice", "short"),
		"empty username":    credentials("", "correct horse"),
		"space in username": credentials("al ice", "correct horse"),
		"long username":     credentials(strings.Repeat("a", 33), "correct horse"),
		"not JSON":          "username=alice",
	} {
		t.Run(name, func(t *testing.T) {
			c := newClient(t, newServer(t))
			if res := c.do(http.MethodPost, "/api/v1/setup", body); res.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", res.Code)
			}
			if !setupRequired(t, c) {
				t.Error("a refused setup used up the first sign-up")
			}
		})
	}
}

func TestPasswordsAreStoredWithArgon2id(t *testing.T) {
	db := openStore(t)
	h := server.New(options(t, db))
	if res := newClient(t, h).do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("status = %d", res.Code)
	}
	u, err := db.UserByUsername(t.Context(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u.PasswordHash, "$argon2id$") {
		t.Errorf("stored password = %q, want an argon2id hash", u.PasswordHash)
	}
}

func TestSignInAndSignOut(t *testing.T) {
	h := newServer(t)
	if res := newClient(t, h).do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	c := newClient(t, h)

	for name, body := range map[string]string{
		"wrong password": credentials("alice", "wrong horse"),
		"unknown user":   credentials("bob", "correct horse"),
	} {
		res := c.do(http.MethodPost, "/api/v1/session", body)
		if res.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", name, res.Code)
		}
		if c.cookie != nil {
			t.Fatalf("%s: signed in", name)
		}
	}

	res := c.do(http.MethodPost, "/api/v1/session", credentials("Alice", "correct horse"))
	if res.Code != http.StatusOK {
		t.Fatalf("sign in: status = %d, body %s", res.Code, res.Body)
	}
	if s := decodeSession(t, res); s.User.Username != "alice" || !s.User.Owner {
		t.Errorf("signed in as %+v", s.User)
	}
	if res := c.do(http.MethodGet, "/api/v1/session", ""); res.Code != http.StatusOK {
		t.Fatalf("GET /session after sign-in: status = %d", res.Code)
	}

	stolen := c.cookie
	if res := c.do(http.MethodDelete, "/api/v1/session", ""); res.Code != http.StatusNoContent {
		t.Fatalf("sign out: status = %d", res.Code)
	}
	if c.cookie != nil {
		t.Error("sign-out didn't clear the cookie")
	}
	c.cookie = stolen
	if res := c.do(http.MethodGet, "/api/v1/session", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("the signed-out token still works: status = %d", res.Code)
	}
}

func TestARequestWithoutThePermissionIsRefusedAndChangesNothing(t *testing.T) {
	db := openStore(t)
	calls := 0
	h := server.NewWithRoute(options(t, db), "POST /api/v1/test", access.ManageUsers, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusNoContent)
	})
	owner := newClient(t, h)
	if res := owner.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	hash, err := password.Hash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateUser(t.Context(), "bob", hash, time.Now()); err != nil {
		t.Fatal(err)
	}
	bob := newClient(t, h)
	if res := bob.do(http.MethodPost, "/api/v1/session", credentials("bob", "correct horse")); res.Code != http.StatusOK {
		t.Fatalf("bob signs in: status = %d", res.Code)
	}
	if s := decodeSession(t, bob.do(http.MethodGet, "/api/v1/session", "")); len(s.Permissions) != 0 || s.User.Owner {
		t.Errorf("bob without Grants = %+v", s)
	}

	if res := newClient(t, h).do(http.MethodPost, "/api/v1/test", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: status = %d, want 401", res.Code)
	}
	res := bob.do(http.MethodPost, "/api/v1/test", "")
	if res.Code != http.StatusForbidden {
		t.Errorf("bob without the Permission: status = %d, want 403", res.Code)
	}
	if got := decode(t, res); got["error"] == nil {
		t.Errorf("refusal body = %v, want an error", got)
	}
	if calls != 0 {
		t.Fatalf("the handler ran %d times for refused requests", calls)
	}

	if res := owner.do(http.MethodPost, "/api/v1/test", ""); res.Code != http.StatusNoContent {
		t.Errorf("Owner with no Grants: status = %d, want 204", res.Code)
	}
	if calls != 1 {
		t.Errorf("the handler ran %d times, want once for the Owner", calls)
	}
}

// routeRequest turns a route pattern like "GET /api/v1/x/{id}" into a
// method and a concrete path.
func routeRequest(pattern string) (method, target string) {
	method, target, _ = strings.Cut(pattern, " ")
	for {
		i := strings.Index(target, "{")
		if i < 0 {
			return method, target
		}
		j := strings.Index(target[i:], "}")
		target = target[:i] + "1" + target[i+j+1:]
	}
}

func TestEveryRouteDeclaresWhatItNeedsAndRefusesAnonymousCallers(t *testing.T) {
	o := options(t, openStore(t))
	needs := server.RouteNeeds(o)
	if len(needs) == 0 {
		t.Fatal("no routes")
	}
	h := server.New(o)
	for pattern, need := range needs {
		if need == "" {
			t.Errorf("%s declares no need", pattern)
		}
		if need == "public" {
			continue
		}
		method, target := routeRequest(pattern)
		if res := newClient(t, h).do(method, target, ""); res.Code != http.StatusUnauthorized {
			t.Errorf("anonymous %s: status = %d, want 401", pattern, res.Code)
		}
	}
}

func TestAnOwnerIsRefusedNowhere(t *testing.T) {
	o := options(t, openStore(t))
	h := server.New(o)
	if res := newClient(t, h).do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	for pattern, need := range server.RouteNeeds(o) {
		if need == "egress" {
			continue // for Egresses, which have no session
		}
		owner := newClient(t, h)
		if res := owner.do(http.MethodPost, "/api/v1/session", credentials("alice", "correct horse")); res.Code != http.StatusOK {
			t.Fatalf("sign in: status = %d", res.Code)
		}
		method, target := routeRequest(pattern)
		if res := owner.do(method, target, ""); res.Code == http.StatusUnauthorized || res.Code == http.StatusForbidden {
			t.Errorf("Owner %s: status = %d", pattern, res.Code)
		}
	}
}

func TestCrossSiteWritesAreRefused(t *testing.T) {
	h := newServer(t)
	c := newClient(t, h)
	res := c.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse"), "Sec-Fetch-Site", "cross-site")
	if res.Code != http.StatusForbidden {
		t.Errorf("cross-site setup: status = %d, want 403", res.Code)
	}
	if !setupRequired(t, c) {
		t.Error("a cross-site request created the Owner")
	}
}

func TestSigningOutWithAnExpiredOrUnknownSessionStillClearsTheCookie(t *testing.T) {
	c := newClient(t, newServer(t))
	c.cookie = &http.Cookie{Name: sessionCookie, Value: "long-gone"}
	if res := c.do(http.MethodDelete, "/api/v1/session", ""); res.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", res.Code)
	}
	if c.cookie != nil {
		t.Error("the stale cookie wasn't cleared")
	}
}
