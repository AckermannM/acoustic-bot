package egress

import (
	"bufio"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/egress/wire"
)

// handshakeTimeout bounds a proxy client's SOCKS5 handshake, including
// the Egress connecting to the destination.
const handshakeTimeout = 45 * time.Second

func (h *Hub) acceptProxy(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				h.o.Log.Error("egress proxy: accept", "err", err)
			}
			return
		}
		h.mu.Lock()
		if h.closed {
			h.mu.Unlock()
			c.Close()
			return
		}
		h.conns[c] = struct{}{}
		h.wg.Add(1)
		h.mu.Unlock()
		go func() {
			defer h.wg.Done()
			h.proxyConn(c)
			h.mu.Lock()
			delete(h.conns, c)
			h.mu.Unlock()
		}()
	}
}

// proxyConn serves one SOCKS5 client (RFC 1928, with username/password
// authentication from RFC 1929): CONNECT only, through the Egress its
// Lease names.
func (h *Hub) proxyConn(c net.Conn) {
	_ = c.SetDeadline(time.Now().Add(handshakeTimeout))
	r := bufio.NewReader(c)
	l, err := h.socksAuth(r, c)
	if err != nil {
		c.Close()
		return
	}
	host, port, err := socksRequest(r)
	if err != nil {
		var se socksError
		if errors.As(err, &se) {
			_ = socksReply(c, byte(se))
		}
		c.Close()
		return
	}
	sess := h.session(l.id)
	if sess == nil {
		_ = socksReply(c, wire.NetworkUnreachable)
		c.Close()
		return
	}
	st, err := sess.OpenStream()
	if err != nil {
		_ = socksReply(c, wire.NetworkUnreachable)
		c.Close()
		return
	}
	_ = st.SetDeadline(time.Now().Add(handshakeTimeout))
	code := wire.GeneralFailure
	if err := wire.WriteRequest(st, host, port); err == nil {
		if rc, err := wire.ReadReply(st); err == nil {
			code = rc
		}
	}
	if code != wire.Succeeded {
		_ = socksReply(c, code)
		st.Close()
		c.Close()
		return
	}
	if err := socksReply(c, wire.Succeeded); err != nil {
		st.Close()
		c.Close()
		return
	}
	_ = st.SetDeadline(time.Time{})
	_ = c.SetDeadline(time.Time{})
	// What the client sent before the reply is still in r.
	up, down := wire.Pipe(&bufferedConn{Conn: c, r: r}, st)
	l.bytes.Add(up + down)
	if h.o.Traffic != nil {
		h.o.Traffic(l.id, up, down)
	}
}

// bufferedConn reads through r, which holds what was read ahead of it.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

func (b *bufferedConn) CloseWrite() error {
	if cw, ok := b.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return b.Close()
}

const (
	socksVersion   = 0x05
	authVersion    = 0x01
	methodUserPass = 0x02
	methodNone     = 0xFF
	cmdConnect     = 0x01
	atypIPv4       = 0x01
	atypDomain     = 0x03
	atypIPv6       = 0x04

	replyCommandNotSupported = 0x07
	replyAddressNotSupported = 0x08
)

// socksError is a request the proxy refuses with that reply code.
type socksError byte

func (e socksError) Error() string { return "socks5: refused with " + strconv.Itoa(int(e)) }

// socksAuth negotiates username/password authentication and returns the
// Lease whose token is the password.
func (h *Hub) socksAuth(r *bufio.Reader, w io.Writer) (*Lease, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	if hdr[0] != socksVersion {
		return nil, errors.New("socks5: not SOCKS5")
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(r, methods); err != nil {
		return nil, err
	}
	hasUserPass := false
	for _, m := range methods {
		hasUserPass = hasUserPass || m == methodUserPass
	}
	if !hasUserPass {
		_, _ = w.Write([]byte{socksVersion, methodNone})
		return nil, errors.New("socks5: the client offers no username/password")
	}
	if _, err := w.Write([]byte{socksVersion, methodUserPass}); err != nil {
		return nil, err
	}
	if ver, err := r.ReadByte(); err != nil || ver != authVersion {
		return nil, errors.New("socks5: bad authentication")
	}
	user, err := readShortString(r)
	if err != nil {
		return nil, err
	}
	pass, err := readShortString(r)
	if err != nil {
		return nil, err
	}
	l := h.lease(pass)
	if l == nil || subtle.ConstantTimeCompare([]byte(user), []byte(leaseUser)) != 1 {
		_, _ = w.Write([]byte{authVersion, 0x01})
		return nil, errors.New("socks5: unknown lease")
	}
	if _, err := w.Write([]byte{authVersion, 0x00}); err != nil {
		return nil, err
	}
	return l, nil
}

// socksRequest reads a CONNECT request's destination.
func socksRequest(r *bufio.Reader) (string, uint16, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return "", 0, err
	}
	if hdr[0] != socksVersion {
		return "", 0, errors.New("socks5: not SOCKS5")
	}
	var host string
	switch hdr[3] {
	case atypIPv4:
		var b [4]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", 0, err
		}
		host = netip.AddrFrom4(b).String()
	case atypIPv6:
		var b [16]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", 0, err
		}
		host = netip.AddrFrom16(b).String()
	case atypDomain:
		s, err := readShortString(r)
		if err != nil {
			return "", 0, err
		}
		if s == "" {
			return "", 0, socksError(replyAddressNotSupported)
		}
		host = s
	default:
		return "", 0, socksError(replyAddressNotSupported)
	}
	var p [2]byte
	if _, err := io.ReadFull(r, p[:]); err != nil {
		return "", 0, err
	}
	if hdr[1] != cmdConnect {
		return "", 0, socksError(replyCommandNotSupported)
	}
	return host, binary.BigEndian.Uint16(p[:]), nil
}

func readShortString(r *bufio.Reader) (string, error) {
	n, err := r.ReadByte()
	if err != nil {
		return "", err
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	return string(b), nil
}

// socksReply answers a request. The bound address is always 0.0.0.0:0:
// the real one is on the Egress, and clients don't use it for CONNECT.
func socksReply(w io.Writer, code byte) error {
	_, err := w.Write([]byte{socksVersion, code, 0x00, atypIPv4, 0, 0, 0, 0, 0, 0})
	return err
}
