package egress_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/proxy"

	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/egress/agent"
)

// home is an Egress on a home network: its Dialer reaches the "internet",
// a local echo server, at whatever public address a name resolves to, and
// records who dialled.
type home struct {
	name   string
	echo   net.Listener
	mu     sync.Mutex
	dialed []netip.AddrPort
}

func newHome(t *testing.T, name string) *home {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	h := &home{name: name, echo: ln}
	// The echo server says which home the connection came from, then
	// echoes lines.
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.WriteString(c, "hello from "+name+"\n")
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return h
}

func (h *home) dialer() *agent.Dialer {
	return &agent.Dialer{
		Allow: agent.DefaultAllowlist(),
		Resolve: func(_ context.Context, host string) ([]netip.Addr, error) {
			switch host {
			case "media.googlevideo.com":
				return []netip.Addr{netip.MustParseAddr("198.51.100.7")}, nil
			case "lan.youtube.com":
				return []netip.Addr{netip.MustParseAddr("192.168.1.1")}, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		},
		DialIP: func(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
			h.mu.Lock()
			h.dialed = append(h.dialed, to)
			h.mu.Unlock()
			var d net.Dialer
			return d.DialContext(ctx, "tcp", h.echo.Addr().String())
		},
	}
}

type traffic struct {
	mu       sync.Mutex
	up, down map[int64]int64
	changed  chan struct{}
}

func (tr *traffic) add(id, up, down int64) {
	tr.mu.Lock()
	tr.up[id] += up
	tr.down[id] += down
	tr.mu.Unlock()
	select {
	case tr.changed <- struct{}{}:
	default:
	}
}

func newHub(t *testing.T) (*egress.Hub, *traffic) {
	t.Helper()
	tr := &traffic{up: map[int64]int64{}, down: map[int64]int64{}, changed: make(chan struct{}, 1)}
	hub := egress.NewHub(egress.Options{Traffic: tr.add})
	if err := hub.ListenProxy(t.Context(), "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Close)
	return hub, tr
}

// pair connects h to the hub as Egress id over an in-memory tunnel, and
// waits until the hub has it. served is closed once the hub lets go of
// the tunnel.
func pair(t *testing.T, hub *egress.Hub, id int64, h *home) (disconnect func(), served <-chan struct{}) {
	t.Helper()
	hostEnd, homeEnd := net.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	up := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = hub.Serve(ctx, id, hostEnd, func() { close(up) })
	}()
	go func() { _ = agent.Serve(ctx, homeEnd, h.dialer()) }()
	<-up
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return func() {
		homeEnd.Close()
		<-done
	}, done
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// socksDial connects through the proxy URL a Lease gives yt-dlp.
func socksDial(t *testing.T, proxyURL, target string) (net.Conn, error) {
	t.Helper()
	u, err := url.Parse(proxyURL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "socks5h" {
		t.Fatalf("proxy scheme = %q, want socks5h so names resolve on the Egress", u.Scheme)
	}
	pass, _ := u.User.Password()
	d, err := proxy.SOCKS5("tcp", u.Host, &proxy.Auth{User: u.User.Username(), Password: pass}, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	return d.Dial("tcp", target)
}

func greeting(t *testing.T, c net.Conn) string {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		t.Fatalf("read greeting: %v", err)
	}
	return strings.TrimSpace(line)
}

func TestAConnectionThroughALeaseLeavesFromItsEgress(t *testing.T) {
	hub, _ := newHub(t)
	alice, bob := newHome(t, "alice"), newHome(t, "bob")
	pair(t, hub, 1, alice)
	pair(t, hub, 2, bob)

	lease, err := hub.Lease(2)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	if u, _ := url.Parse(lease.URL()); u.Hostname() != "127.0.0.1" {
		t.Errorf("proxy URL %s, want one on 127.0.0.1", lease.URL())
	}
	c, err := socksDial(t, lease.URL(), "media.googlevideo.com:443")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := greeting(t, c); got != "hello from bob" {
		t.Errorf("greeting = %q, want hello from bob", got)
	}
	bob.mu.Lock()
	defer bob.mu.Unlock()
	if len(bob.dialed) != 1 || bob.dialed[0] != netip.MustParseAddrPort("198.51.100.7:443") {
		t.Errorf("bob's Egress dialled %v, want 198.51.100.7:443", bob.dialed)
	}
	if len(alice.dialed) != 0 {
		t.Errorf("alice's Egress dialled %v, want nothing", alice.dialed)
	}
}

func TestTheProxyListensOnLoopbackOnly(t *testing.T) {
	hub := egress.NewHub(egress.Options{})
	defer hub.Close()
	for _, addr := range []string{"0.0.0.0:0", ":0", "[::]:0", "192.0.2.1:1080"} {
		if err := hub.ListenProxy(t.Context(), addr); err == nil {
			t.Errorf("ListenProxy(%q) succeeded, want refused", addr)
		}
	}
}

func TestALeaseNeedsAConnectedEgress(t *testing.T) {
	hub, _ := newHub(t)
	if _, err := hub.Lease(7); !errors.Is(err, egress.ErrOffline) {
		t.Errorf("lease an unknown Egress: err = %v, want ErrOffline", err)
	}
	disconnect, _ := pair(t, hub, 7, newHome(t, "carol"))
	lease, err := hub.Lease(7)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	disconnect()
	if hub.Connected(7) {
		t.Error("still connected after the tunnel closed")
	}
	if _, err := socksDial(t, lease.URL(), "media.googlevideo.com:443"); err == nil {
		t.Error("dial through an offline Egress succeeded")
	}
	if _, err := hub.Lease(7); !errors.Is(err, egress.ErrOffline) {
		t.Errorf("lease after disconnect: err = %v, want ErrOffline", err)
	}
}

func TestTheProxyRefusesUnknownOrReleasedLeases(t *testing.T) {
	hub, _ := newHub(t)
	pair(t, hub, 1, newHome(t, "alice"))
	lease, err := hub.Lease(1)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(lease.URL())
	u.User = url.UserPassword("lease", "guessed")
	if _, err := socksDial(t, u.String(), "media.googlevideo.com:443"); err == nil {
		t.Error("dial with a guessed lease succeeded")
	}
	lease.Release()
	if _, err := socksDial(t, lease.URL(), "media.googlevideo.com:443"); err == nil {
		t.Error("dial with a released lease succeeded")
	}
}

func TestTheEgressRefusalReachesTheProxyClient(t *testing.T) {
	hub, _ := newHub(t)
	home := newHome(t, "alice")
	pair(t, hub, 1, home)
	lease, err := hub.Lease(1)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	for _, target := range []string{"lan.youtube.com:80", "example.org:443", "192.168.1.1:80"} {
		if c, err := socksDial(t, lease.URL(), target); err == nil {
			c.Close()
			t.Errorf("dial %s succeeded, want refused by the Egress", target)
		}
	}
	home.mu.Lock()
	if len(home.dialed) != 0 {
		t.Errorf("the Egress dialled %v, want nothing", home.dialed)
	}
	home.mu.Unlock()
	// The tunnel survives refusals.
	c, err := socksDial(t, lease.URL(), "media.googlevideo.com:443")
	if err != nil {
		t.Fatalf("dial after refusals: %v", err)
	}
	c.Close()
}

func TestTrafficIsCountedPerEgress(t *testing.T) {
	hub, tr := newHub(t)
	pair(t, hub, 3, newHome(t, "dave"))
	lease, err := hub.Lease(3)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	c, err := socksDial(t, lease.URL(), "media.googlevideo.com:443")
	if err != nil {
		t.Fatal(err)
	}
	greeting(t, c) // "hello from dave\n": 16 bytes down
	if _, err := io.WriteString(c, "ping\n"); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(c, buf); err != nil { // the echo: 5 more down
		t.Fatal(err)
	}
	c.Close()
	waitFor(t, func() bool {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		return tr.up[3] == 5 && tr.down[3] == 21
	})
	if got := lease.Bytes(); got != 26 {
		t.Errorf("lease carried %d bytes, want 26", got)
	}
}

func TestDisconnectEndsAnEgressTunnel(t *testing.T) {
	hub, _ := newHub(t)
	pair(t, hub, 4, newHome(t, "erin"))
	hub.Disconnect(4)
	waitFor(t, func() bool { return !hub.Connected(4) })
}

func TestANewTunnelReplacesTheOldOne(t *testing.T) {
	hub, _ := newHub(t)
	first := newHome(t, "first")
	second := newHome(t, "second")
	_, firstServed := pair(t, hub, 5, first)
	pair(t, hub, 5, second)
	<-firstServed
	lease, err := hub.Lease(5)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	c, err := socksDial(t, lease.URL(), "media.googlevideo.com:443")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := greeting(t, c); got != "hello from second" {
		t.Errorf("greeting = %q, want hello from second", got)
	}
}
