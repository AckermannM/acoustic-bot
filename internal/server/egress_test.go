package server_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/proxy"

	"github.com/AckermannM/acoustic-bot/internal/egress/agent"
)

type pairingBody struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type egressBody struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Owner struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	} `json:"owner"`
	Connected  bool       `json:"connected"`
	LastSeenAt *time.Time `json:"lastSeenAt"`
	BytesUp    int64      `json:"bytesUp"`
	BytesDown  int64      `json:"bytesDown"`
	Paused     bool       `json:"paused"`
	// SharedWithYou is set for an Egress someone else shared with the
	// caller.
	SharedWithYou bool `json:"sharedWithYou"`
}

type checkBody struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// checkThroughProxy stands in for the yt-dlp check: it fetches a line from
// www.youtube.com through the proxy URL it is given.
func checkThroughProxy(_ context.Context, proxyURL string) (string, error) {
	u, err := url.Parse(proxyURL)
	if err != nil {
		return "", err
	}
	pass, _ := u.User.Password()
	d, err := proxy.SOCKS5("tcp", u.Host, &proxy.Auth{User: u.User.Username(), Password: pass}, proxy.Direct)
	if err != nil {
		return "", err
	}
	c, err := d.Dial("tcp", "www.youtube.com:443")
	if err != nil {
		return "", err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// internet is what an Egress reaches: www.youtube.com, served by a local
// listener that greets with the Egress's name.
func internet(t *testing.T, name string) *agent.Dialer {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, "youtube via "+name+"\n")
			c.Close()
		}
	}()
	return &agent.Dialer{
		Allow: agent.DefaultAllowlist(),
		Resolve: func(_ context.Context, host string) ([]netip.Addr, error) {
			if host == "www.youtube.com" {
				return []netip.Addr{netip.MustParseAddr("198.51.100.7")}, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		},
		DialIP: func(ctx context.Context, _ netip.AddrPort) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", ln.Addr().String())
		},
	}
}

// homeEgress is an acoustic-bot-egress container at someone's home.
type homeEgress struct {
	// exited is closed when it stops, with err why.
	exited chan struct{}
	err    error
	cancel context.CancelFunc
}

// stop stops it and waits.
func (e *homeEgress) stop() {
	e.cancel()
	<-e.exited
}

// startEgress runs an Egress against the Host at baseURL, as if started
// with ACOUSTIC_URL and ACOUSTIC_PAIRING_TOKEN (token may be "" once it
// has a credential in dataDir).
func startEgress(t *testing.T, baseURL, token, dataDir, name string) *homeEgress {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	e := &homeEgress{exited: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(e.exited)
		e.err = agent.Run(ctx, agent.Config{
			URL:          baseURL,
			PairingToken: token,
			DataDir:      dataDir,
			Dialer:       internet(t, name),
			RetryDelay:   10 * time.Millisecond,
		})
	}()
	t.Cleanup(e.stop)
	return e
}

func (c *client) egresses() []egressBody {
	c.t.Helper()
	res := c.do(http.MethodGet, "/api/v1/egresses", "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("GET /egresses: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[[]egressBody](c.t, res)
}

func (c *client) addEgress(name string) string {
	c.t.Helper()
	res := c.do(http.MethodPost, "/api/v1/egresses/pairings", mustJSON(map[string]string{"name": name}))
	if res.Code != http.StatusCreated {
		c.t.Fatalf("Add egress: status = %d, body %s", res.Code, res.Body)
	}
	p := decodeAs[pairingBody](c.t, res)
	if p.Token == "" || !p.ExpiresAt.After(time.Now()) {
		c.t.Fatalf("pairing = %+v", p)
	}
	return p.Token
}

// waitForEgress waits until c sees an Egress named name in the state
// want, and returns it.
func (c *client) waitForEgress(name string, want func(egressBody) bool) egressBody {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		for _, e := range c.egresses() {
			if e.Name == name && want(e) {
				return e
			}
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("Egress %q never reached the wanted state: %+v", name, c.egresses())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func connected(e egressBody) bool { return e.Connected }

// serveHTTP serves the Host over real HTTP, as Traefik would reach it.
func (h *host) serveHTTP() string {
	h.t.Helper()
	srv := httptest.NewServer(h.h)
	h.t.Cleanup(srv.Close)
	return srv.URL
}

func TestAnAdminPairsAnEgressThatCarriesTheTestThroughItsHome(t *testing.T) {
	h := newHost(t)
	base := h.serveHTTP()
	token := h.owner.addEgress("Home")
	if got := h.owner.egresses(); len(got) != 0 {
		t.Errorf("before pairing: %+v, want none", got)
	}

	data := t.TempDir()
	startEgress(t, base, token, data, "alice's home")
	e := h.owner.waitForEgress("Home", connected)
	if e.Owner.Username != "alice" || e.LastSeenAt == nil {
		t.Errorf("Egress = %+v, want alice's, seen", e)
	}
	if info, err := os.Stat(filepath.Join(data, agent.CredentialFile)); err != nil {
		t.Errorf("credential not kept in the volume: %v", err)
	} else if info.Mode().Perm() != 0o600 {
		t.Errorf("credential file mode = %v, want 0600", info.Mode().Perm())
	}

	res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/egresses/%d/test", e.ID), "")
	if res.Code != http.StatusOK {
		t.Fatalf("Test: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[checkBody](t, res); !got.OK || got.Message != "youtube via alice's home" {
		t.Errorf("Test = %+v, want ok through alice's home", got)
	}
	e = h.owner.waitForEgress("Home", func(e egressBody) bool { return e.BytesDown > 0 })
	if e.BytesDown != int64(len("youtube via alice's home\n")) {
		t.Errorf("bytes down = %d, want the greeting's %d", e.BytesDown, len("youtube via alice's home\n"))
	}
}

func TestAPairingTokenWorksOnce(t *testing.T) {
	h := newHost(t)
	token := h.owner.addEgress("Home")
	anon := newClient(t, h.h)
	pair := mustJSON(map[string]string{"token": token})
	res := anon.do(http.MethodPost, "/api/v1/egress/pair", pair)
	if res.Code != http.StatusCreated {
		t.Fatalf("pair: status = %d, body %s", res.Code, res.Body)
	}
	if res := anon.do(http.MethodPost, "/api/v1/egress/pair", pair); res.Code != http.StatusUnauthorized {
		t.Errorf("pair again: status = %d, want 401", res.Code)
	}
	if res := anon.do(http.MethodPost, "/api/v1/egress/pair", `{"token":"made-up"}`); res.Code != http.StatusUnauthorized {
		t.Errorf("pair with a made-up token: status = %d, want 401", res.Code)
	}
	if got := h.owner.egresses(); len(got) != 1 || got[0].Name != "Home" || got[0].Connected {
		t.Errorf("Egresses = %+v, want Home, not yet connected", got)
	}
}

func TestAnEgressReconnectsWithTheCredentialInItsVolume(t *testing.T) {
	h := newHost(t)
	base := h.serveHTTP()
	data := t.TempDir()
	first := startEgress(t, base, h.owner.addEgress("Home"), data, "home")
	h.owner.waitForEgress("Home", connected)
	first.stop()
	h.owner.waitForEgress("Home", func(e egressBody) bool { return !e.Connected })

	// Restarted with the token it was first started with: already used,
	// but the credential makes it unnecessary.
	startEgress(t, base, "", data, "home")
	h.owner.waitForEgress("Home", connected)
	if got := h.owner.egresses(); len(got) != 1 {
		t.Errorf("Egresses = %+v, want the one", got)
	}
}

func TestTheTunnelNeedsACredential(t *testing.T) {
	h := newHost(t)
	base := h.serveHTTP()
	for _, auth := range []string{"", "Bearer made-up"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/api/v1/egress/tunnel", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("tunnel with %q: status = %d, want 401", auth, res.StatusCode)
		}
	}
}

func TestRevokingAnEgressDisconnectsItForGood(t *testing.T) {
	h := newHost(t)
	base := h.serveHTTP()
	e := startEgress(t, base, h.owner.addEgress("Home"), t.TempDir(), "home")
	got := h.owner.waitForEgress("Home", connected)

	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/egresses/%d", got.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("revoke: status = %d, body %s", res.Code, res.Body)
	}
	if all := h.owner.egresses(); len(all) != 0 {
		t.Errorf("after revoke: %+v, want none", all)
	}
	select {
	case <-e.exited:
		if !errors.Is(e.err, agent.ErrRevoked) {
			t.Errorf("the Egress stopped with %v, want ErrRevoked", e.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the revoked Egress kept running")
	}
}

func TestEgressesBelongToWhoPairedThem(t *testing.T) {
	h := newHost(t)
	base := h.serveHTTP()
	bob, bobUser := h.addUser("bob")
	carol, _ := h.addUser("carol")

	if res := bob.do(http.MethodPost, "/api/v1/egresses/pairings", `{"name":"Bob's"}`); res.Code != http.StatusForbidden {
		t.Errorf("Add egress without Pair an egress: status = %d, want 403", res.Code)
	}
	h.grant(toUser(h.role("Admin"), bobUser))
	startEgress(t, base, bob.addEgress("Bob's"), t.TempDir(), "bob's home")
	startEgress(t, base, h.owner.addEgress("Alice's"), t.TempDir(), "alice's home")
	bobs := h.owner.waitForEgress("Bob's", connected)
	alices := h.owner.waitForEgress("Alice's", connected)

	if got := bob.egresses(); len(got) != 1 || got[0].ID != bobs.ID {
		t.Errorf("bob sees %+v, want only his own", got)
	}
	if got := carol.egresses(); len(got) != 0 {
		t.Errorf("carol sees %+v, want none", got)
	}
	if res := bob.do(http.MethodPost, fmt.Sprintf("/api/v1/egresses/%d/test", alices.ID), ""); res.Code != http.StatusNotFound {
		t.Errorf("bob tests alice's: status = %d, want 404", res.Code)
	}
	if res := bob.do(http.MethodDelete, fmt.Sprintf("/api/v1/egresses/%d", alices.ID), ""); res.Code != http.StatusNotFound {
		t.Errorf("bob revokes alice's: status = %d, want 404", res.Code)
	}
	// An Owner sees and removes any Egress, but uses only those shared
	// with them.
	if res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/egresses/%d/test", bobs.ID), ""); res.Code != http.StatusForbidden {
		t.Errorf("the Owner tests bob's: status = %d, want 403", res.Code)
	}
	if res := bob.do(http.MethodPost, fmt.Sprintf("/api/v1/egresses/%d/test", bobs.ID), ""); res.Code != http.StatusOK {
		t.Errorf("bob tests his own: status = %d, want 200", res.Code)
	}
	// Someone bob shares it with sees it and may test it too, but not
	// pause or revoke it.
	if res := bob.do(http.MethodPost, fmt.Sprintf("/api/v1/egresses/%d/shares", bobs.ID), `{"username":"carol"}`); res.Code != http.StatusCreated && res.Code != http.StatusOK {
		t.Fatalf("share with carol: status = %d, body %s", res.Code, res.Body)
	}
	if got := carol.egresses(); len(got) != 1 || got[0].ID != bobs.ID || !got[0].SharedWithYou {
		t.Errorf("carol sees %+v, want bob's, shared with her", got)
	}
	res := carol.do(http.MethodPost, fmt.Sprintf("/api/v1/egresses/%d/test", bobs.ID), "")
	if res.Code != http.StatusOK || !decodeAs[checkBody](t, res).OK {
		t.Errorf("carol tests bob's shared one: status = %d, body %s", res.Code, res.Body)
	}
	if res := carol.do(http.MethodPatch, fmt.Sprintf("/api/v1/egresses/%d", bobs.ID), `{"paused":true}`); res.Code != http.StatusNotFound {
		t.Errorf("carol pauses bob's: status = %d, want 404", res.Code)
	}
	uses := decodeAs[[]struct {
		Who string `json:"who"`
	}](t, bob.do(http.MethodGet, fmt.Sprintf("/api/v1/egresses/%d/uses", bobs.ID), ""))
	if len(uses) != 2 || uses[0].Who != "carol (Test)" || uses[1].Who != "bob (Test)" {
		t.Errorf("usage log = %+v, want carol's Test, then bob's", uses)
	}
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/egresses/%d", bobs.ID), ""); res.Code != http.StatusNoContent {
		t.Errorf("the Owner removes bob's: status = %d, want 204", res.Code)
	}
	if got := bob.egresses(); len(got) != 0 {
		t.Errorf("bob sees %+v after the Owner removed it, want none", got)
	}
}

func TestTestingAnOfflineEgressSaysSo(t *testing.T) {
	h := newHost(t)
	token := h.owner.addEgress("Home")
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/egress/pair", mustJSON(map[string]string{"token": token})); res.Code != http.StatusCreated {
		t.Fatalf("pair: status = %d", res.Code)
	}
	e := h.owner.egresses()[0]
	if res := h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/egresses/%d/test", e.ID), ""); res.Code != http.StatusConflict {
		t.Errorf("Test while offline: status = %d, want 409", res.Code)
	}
}
