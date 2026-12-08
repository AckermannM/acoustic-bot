// Package egress is the Host side of the residential Egress (PRD 3.2):
// it holds the tunnels that paired Egresses keep open to the Host, and
// offers yt-dlp a SOCKS5 proxy on 127.0.0.1 whose connections leave
// through one of them.
//
// A yt-dlp job takes a Lease on the Egress it should use and passes the
// Lease's URL to yt-dlp as its proxy; every connection made with that URL
// goes out through that Egress, and the bytes are counted for it. Which
// Egress a job may use is the Router's to decide: a yt-dlp job asks it for
// a Route rather than leasing an Egress itself.
package egress

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"sync"
	"sync/atomic"

	"github.com/hashicorp/yamux"

	"github.com/AckermannM/acoustic-bot/internal/egress/wire"
)

// ErrOffline is returned for an Egress that has no tunnel to the Host.
var ErrOffline = errors.New("egress: the Egress is not connected")

// Options configures a Hub.
type Options struct {
	// Traffic hears, when a proxied connection ends, how many bytes it
	// sent (up) and received (down) through Egress id. Optional.
	Traffic func(id, up, down int64)
	// Log reports proxy and tunnel errors; slog.Default() if nil.
	Log *slog.Logger
}

// Hub holds the connected Egresses and the proxy that uses them.
type Hub struct {
	o Options

	mu       sync.Mutex
	sessions map[int64]*yamux.Session
	leases   map[string]*Lease
	conns    map[net.Conn]struct{} // the proxy's open client connections
	proxy    net.Listener
	closed   bool
	// changed is closed, and replaced, when an Egress connects.
	changed chan struct{}
	wg      sync.WaitGroup
}

// NewHub returns a Hub with no Egresses and no proxy yet.
func NewHub(o Options) *Hub {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Hub{o: o, sessions: map[int64]*yamux.Session{}, leases: map[string]*Lease{}, conns: map[net.Conn]struct{}{}, changed: make(chan struct{})}
}

// ListenProxy starts the SOCKS5 proxy on addr, which must be a loopback
// address: the proxy is for yt-dlp on the Host only. Port 0 picks a free
// port.
func (h *Hub) ListenProxy(ctx context.Context, addr string) error {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || !ap.Addr().IsLoopback() {
		return fmt.Errorf("egress: the proxy listens on a loopback address only, not %q", addr)
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", ap.String())
	if err != nil {
		return err
	}
	h.mu.Lock()
	if h.closed || h.proxy != nil {
		h.mu.Unlock()
		ln.Close()
		return errors.New("egress: the proxy is closed or already listening")
	}
	h.proxy = ln
	h.wg.Add(1)
	h.mu.Unlock()
	go func() {
		defer h.wg.Done()
		h.acceptProxy(ln)
	}()
	return nil
}

// Close stops the proxy and ends every tunnel.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	if h.proxy != nil {
		h.proxy.Close()
	}
	for id, s := range h.sessions {
		s.Close()
		delete(h.sessions, id)
	}
	for c := range h.conns {
		c.Close()
	}
	h.mu.Unlock()
	h.wg.Wait()
}

// Serve runs Egress id's tunnel over conn until conn closes, ctx ends,
// Disconnect is called or a newer tunnel for id replaces it. up, if not
// nil, is called once the tunnel is in use.
func (h *Hub) Serve(ctx context.Context, id int64, conn net.Conn, up func()) error {
	sess, err := yamux.Client(conn, wire.Yamux())
	if err != nil {
		conn.Close()
		return err
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		sess.Close()
		return errors.New("egress: hub closed")
	}
	if old := h.sessions[id]; old != nil {
		old.Close()
	}
	h.sessions[id] = sess
	close(h.changed)
	h.changed = make(chan struct{})
	h.mu.Unlock()
	if up != nil {
		up()
	}
	select {
	case <-sess.CloseChan():
	case <-ctx.Done():
	}
	sess.Close()
	h.mu.Lock()
	if h.sessions[id] == sess {
		delete(h.sessions, id)
	}
	h.mu.Unlock()
	return nil
}

// Connected reports whether Egress id has a tunnel.
func (h *Hub) Connected(id int64) bool {
	return h.session(id) != nil
}

// Changed returns a channel that is closed when an Egress next connects.
func (h *Hub) Changed() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.changed
}

// Disconnect ends Egress id's tunnel, if it has one.
func (h *Hub) Disconnect(id int64) {
	if s := h.session(id); s != nil {
		s.Close()
	}
}

func (h *Hub) session(id int64) *yamux.Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[id]
	if s != nil && s.IsClosed() {
		return nil
	}
	return s
}

// Lease lets one job use Egress id through the proxy until it is
// released. It fails with ErrOffline if the Egress has no tunnel, and
// needs ListenProxy first.
func (h *Hub) Lease(id int64) (*Lease, error) {
	if !h.Connected(id) {
		return nil, ErrOffline
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.proxy == nil {
		return nil, errors.New("egress: the proxy isn't listening")
	}
	l := &Lease{hub: h, id: id, token: rand.Text()}
	l.url = (&url.URL{
		Scheme: "socks5h",
		User:   url.UserPassword(leaseUser, l.token),
		Host:   h.proxy.Addr().String(),
	}).String()
	h.leases[l.token] = l
	return l, nil
}

// leaseUser is the SOCKS5 username of every Lease; the password tells them
// apart.
const leaseUser = "lease"

func (h *Hub) lease(token string) *Lease {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.leases[token]
}

// Lease is one job's use of one Egress.
type Lease struct {
	hub   *Hub
	id    int64
	token string
	url   string
	bytes atomic.Int64
}

// Egress returns the ID of the Egress the Lease uses.
func (l *Lease) Egress() int64 { return l.id }

// URL returns the proxy URL to give yt-dlp (--proxy). It is socks5h, so
// names are resolved on the Egress.
func (l *Lease) URL() string { return l.url }

// Bytes returns how many bytes, both ways, the Lease's connections have
// carried so far.
func (l *Lease) Bytes() int64 { return l.bytes.Load() }

// Release ends the Lease: no new connection can use its URL.
// Connections already open carry on.
func (l *Lease) Release() {
	l.hub.mu.Lock()
	delete(l.hub.leases, l.token)
	l.hub.mu.Unlock()
}
