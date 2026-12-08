package agent

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// ErrNotAllowed is returned for a destination outside the Allowlist.
var ErrNotAllowed = errors.New("egress: destination not on the allowlist")

// ErrBlockedAddress is returned for a destination that is, or resolves to,
// an address in a private, LAN, link-local or other non-public range.
var ErrBlockedAddress = errors.New("egress: destination is in a blocked address range")

// Allowlist is the domains the Egress carries traffic to. A domain covers
// itself and every name under it.
type Allowlist struct {
	// Any turns the allowlist off: every public destination is allowed.
	Any     bool
	Domains []string
}

// defaultDomains are what yt-dlp needs for YouTube and SoundCloud: pages,
// APIs, images and media.
var defaultDomains = []string{
	"youtube.com", "youtu.be", "youtube-nocookie.com", "googlevideo.com", "ytimg.com", "ggpht.com",
	"soundcloud.com", "sndcdn.com",
}

// DefaultAllowlist returns the allowlist the Egress starts with.
func DefaultAllowlist() Allowlist {
	return Allowlist{Domains: append([]string(nil), defaultDomains...)}
}

// AllowlistFromEnv returns the default allowlist extended by
// ACOUSTIC_EGRESS_ALLOW, a comma-separated list of domains, or turned off
// by ACOUSTIC_EGRESS_ALLOW_ANY=true. lookup has the signature of
// os.LookupEnv.
func AllowlistFromEnv(lookup func(string) (string, bool)) (Allowlist, error) {
	a := DefaultAllowlist()
	if v, ok := lookup("ACOUSTIC_EGRESS_ALLOW_ANY"); ok && v != "" {
		on, err := strconv.ParseBool(v)
		if err != nil {
			return Allowlist{}, fmt.Errorf("ACOUSTIC_EGRESS_ALLOW_ANY: %w", err)
		}
		a.Any = on
	}
	if v, ok := lookup("ACOUSTIC_EGRESS_ALLOW"); ok {
		for d := range strings.SplitSeq(v, ",") {
			d = canonicalHost(d)
			d = strings.TrimPrefix(d, ".")
			if d == "" {
				continue
			}
			if strings.ContainsAny(d, " /:@") {
				return Allowlist{}, fmt.Errorf("ACOUSTIC_EGRESS_ALLOW: %q is not a domain", d)
			}
			a.Domains = append(a.Domains, d)
		}
	}
	return a, nil
}

// allows reports whether host, a canonical name, is on the list.
func (a Allowlist) allows(host string) bool {
	if a.Any {
		return true
	}
	for _, d := range a.Domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// Dialer opens connections for the Host, but only to public addresses of
// allowed destinations. The checks run here, on the Egress, so the Host
// can't change them; addresses are checked after DNS resolution, and the
// checked address is the one dialled.
type Dialer struct {
	Allow Allowlist
	// Resolve looks up a name's addresses; net.DefaultResolver's
	// LookupNetIP for "ip" if nil.
	Resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	// DialIP connects to an address over TCP; a net.Dialer if nil.
	DialIP func(ctx context.Context, to netip.AddrPort) (net.Conn, error)
}

// Dial connects to host:port. host is a domain name or an IP address.
func (d *Dialer) Dial(ctx context.Context, host string, port uint16) (net.Conn, error) {
	host = canonicalHost(host)
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		// An address has no name to check against the allowlist.
		if !d.Allow.Any {
			return nil, ErrNotAllowed
		}
		addrs = []netip.Addr{ip}
	} else {
		if !d.Allow.allows(host) {
			return nil, ErrNotAllowed
		}
		addrs, err = d.resolve(ctx, host)
		if err != nil {
			return nil, err
		}
	}
	// One blocked address refuses the name: an allowed domain that
	// resolves into the home network is an attack, not a mistake.
	for _, ip := range addrs {
		if Blocked(ip) {
			return nil, ErrBlockedAddress
		}
	}
	var errs []error
	for _, ip := range addrs {
		conn, err := d.dialIP(ctx, netip.AddrPortFrom(ip.Unmap(), port))
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		return nil, &net.DNSError{Err: "no addresses", Name: host, IsNotFound: true}
	}
	return nil, errors.Join(errs...)
}

func (d *Dialer) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if d.Resolve != nil {
		return d.Resolve(ctx, host)
	}
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func (d *Dialer) dialIP(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	if d.DialIP != nil {
		return d.DialIP(ctx, to)
	}
	var nd net.Dialer
	return nd.DialContext(ctx, "tcp", to.String())
}

// canonicalHost lower-cases host and drops a trailing dot and spaces.
func canonicalHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

// blockedRanges are never reached through an Egress: they belong to the
// home network, the Egress itself or no one.
var blockedRanges = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8",      // this network
		"10.0.0.0/8",     // RFC 1918
		"100.64.0.0/10",  // carrier-grade NAT, RFC 6598
		"127.0.0.0/8",    // loopback
		"169.254.0.0/16", // link-local
		"172.16.0.0/12",  // RFC 1918
		"192.0.0.0/24",   // IETF protocol assignments
		"192.168.0.0/16", // RFC 1918
		"198.18.0.0/15",  // benchmarking
		"224.0.0.0/4",    // multicast
		"240.0.0.0/4",    // reserved, and broadcast
		"::/128",         // unspecified
		"::1/128",        // loopback
		"64:ff9b:1::/48", // local-use NAT64
		"fc00::/7",       // unique local (ULA)
		"fe80::/10",      // link-local
		"fec0::/10",      // site-local, deprecated
		"ff00::/8",       // multicast
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// Blocked reports whether ip is in a range the Egress never connects to:
// private (RFC 1918), carrier-grade NAT, loopback, link-local, unique-local,
// multicast and other non-public ranges. IPv4-mapped IPv6 addresses are
// checked as IPv4.
func Blocked(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range blockedRanges {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
