package agent_test

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/egress/agent"
)

// fakeNet resolves names from a table and records which addresses were
// dialled, handing back one end of a pipe.
type fakeNet struct {
	names  map[string][]netip.Addr
	dialed []netip.AddrPort
}

func (f *fakeNet) resolve(_ context.Context, host string) ([]netip.Addr, error) {
	addrs, ok := f.names[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return addrs, nil
}

func (f *fakeNet) dial(_ context.Context, to netip.AddrPort) (net.Conn, error) {
	f.dialed = append(f.dialed, to)
	a, b := net.Pipe()
	go b.Close()
	return a, nil
}

func addrs(ss ...string) []netip.Addr {
	out := make([]netip.Addr, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParseAddr(s)
	}
	return out
}

func newDialer(f *fakeNet, allow agent.Allowlist) *agent.Dialer {
	return &agent.Dialer{Allow: allow, Resolve: f.resolve, DialIP: f.dial}
}

func TestTheDialerReachesAllowedDomainsAtTheirResolvedAddress(t *testing.T) {
	f := &fakeNet{names: map[string][]netip.Addr{
		"www.youtube.com":                   addrs("198.51.100.7"),
		"rr1---sn-4g5e6nzz.googlevideo.com": addrs("2001:db8::7"),
		"api-v2.soundcloud.com":             addrs("198.51.100.8"),
	}}
	d := newDialer(f, agent.DefaultAllowlist())
	for _, host := range []string{"www.youtube.com", "rr1---sn-4g5e6nzz.googlevideo.com", "API-v2.SoundCloud.com."} {
		conn, err := d.Dial(t.Context(), host, 443)
		if err != nil {
			t.Errorf("dial %s: %v", host, err)
			continue
		}
		conn.Close()
	}
	want := []netip.AddrPort{
		netip.MustParseAddrPort("198.51.100.7:443"),
		netip.MustParseAddrPort("[2001:db8::7]:443"),
		netip.MustParseAddrPort("198.51.100.8:443"),
	}
	if len(f.dialed) != len(want) {
		t.Fatalf("dialled %v, want %v", f.dialed, want)
	}
	for i := range want {
		if f.dialed[i] != want[i] {
			t.Errorf("dial %d went to %v, want %v", i, f.dialed[i], want[i])
		}
	}
}

func TestTheDefaultAllowlistRefusesOtherDomainsAndBareAddresses(t *testing.T) {
	f := &fakeNet{names: map[string][]netip.Addr{
		"example.org":          addrs("198.51.100.9"),
		"notyoutube.com":       addrs("198.51.100.9"),
		"youtube.com.evil.org": addrs("198.51.100.9"),
	}}
	d := newDialer(f, agent.DefaultAllowlist())
	for _, host := range []string{"example.org", "notyoutube.com", "youtube.com.evil.org", "198.51.100.9", "2001:db8::9"} {
		if _, err := d.Dial(t.Context(), host, 443); !errors.Is(err, agent.ErrNotAllowed) {
			t.Errorf("dial %s: err = %v, want ErrNotAllowed", host, err)
		}
	}
	if len(f.dialed) != 0 {
		t.Errorf("dialled %v, want nothing", f.dialed)
	}
}

func TestTheAllowlistIsExtendedByEnvironment(t *testing.T) {
	allow, err := agent.AllowlistFromEnv(func(name string) (string, bool) {
		if name == "ACOUSTIC_EGRESS_ALLOW" {
			return " bandcamp.com, .vimeo.com ,", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeNet{names: map[string][]netip.Addr{
		"bandcamp.com":     addrs("198.51.100.10"),
		"f4.bcbits.com":    addrs("198.51.100.11"),
		"player.vimeo.com": addrs("198.51.100.12"),
		"www.youtube.com":  addrs("198.51.100.13"),
	}}
	d := newDialer(f, allow)
	for _, host := range []string{"bandcamp.com", "player.vimeo.com", "www.youtube.com"} {
		if _, err := d.Dial(t.Context(), host, 443); err != nil {
			t.Errorf("dial %s: %v", host, err)
		}
	}
	if _, err := d.Dial(t.Context(), "f4.bcbits.com", 443); !errors.Is(err, agent.ErrNotAllowed) {
		t.Errorf("dial a domain not added: err = %v, want ErrNotAllowed", err)
	}
}

func TestTheAllowlistCanBeTurnedOffButPrivateRangesStayBlocked(t *testing.T) {
	allow, err := agent.AllowlistFromEnv(func(name string) (string, bool) {
		if name == "ACOUSTIC_EGRESS_ALLOW_ANY" {
			return "true", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeNet{names: map[string][]netip.Addr{
		"example.org": addrs("198.51.100.9"),
		"router.lan":  addrs("192.168.1.1"),
	}}
	d := newDialer(f, allow)
	for _, host := range []string{"example.org", "198.51.100.20"} {
		if _, err := d.Dial(t.Context(), host, 443); err != nil {
			t.Errorf("dial %s: %v", host, err)
		}
	}
	for _, host := range []string{"router.lan", "10.0.0.1"} {
		if _, err := d.Dial(t.Context(), host, 443); !errors.Is(err, agent.ErrBlockedAddress) {
			t.Errorf("dial %s: err = %v, want ErrBlockedAddress", host, err)
		}
	}
}

func TestPrivateLANAndLinkLocalDestinationsAreBlockedAfterResolution(t *testing.T) {
	blocked := []string{
		"10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.178.1", // RFC 1918
		"100.64.0.1", "100.127.255.254", // CGNAT, RFC 6598
		"127.0.0.1", "0.0.0.0", "169.254.169.254", // loopback, this network, link-local
		"224.0.0.251", "255.255.255.255", // multicast, broadcast
		"::1", "::", "fd12:3456::1", "fc00::1", "fe80::1", "ff02::1", // IPv6 loopback, ULA, link-local, multicast
		"::ffff:192.168.1.1", // IPv4-mapped
	}
	for _, ip := range blocked {
		f := &fakeNet{names: map[string][]netip.Addr{
			// A domain on the allowlist that resolves into the home network.
			"rebind.youtube.com": addrs("198.51.100.7", ip),
		}}
		d := newDialer(f, agent.DefaultAllowlist())
		if _, err := d.Dial(t.Context(), "rebind.youtube.com", 443); !errors.Is(err, agent.ErrBlockedAddress) {
			t.Errorf("rebind.youtube.com resolving to %s: err = %v, want ErrBlockedAddress", ip, err)
		}
		if len(f.dialed) != 0 {
			t.Errorf("%s: dialled %v, want nothing", ip, f.dialed)
		}
	}
}

func TestAnUnknownNameIsAResolutionError(t *testing.T) {
	d := newDialer(&fakeNet{}, agent.DefaultAllowlist())
	_, err := d.Dial(t.Context(), "nxdomain.youtube.com", 443)
	var dnsErr *net.DNSError
	if !errors.As(err, &dnsErr) {
		t.Errorf("err = %v, want a DNS error", err)
	}
}
