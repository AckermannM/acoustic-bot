// Package agent is the Egress side of acoustic-bot's residential Egress: it
// pairs with a Host, keeps a tunnel open to it, and makes the connections
// the Host asks for, from the home network's IP address, to allowed public
// destinations only.
package agent

import (
	"context"
	"errors"
	"net"
	"syscall"
	"time"

	"github.com/hashicorp/yamux"

	"github.com/AckermannM/acoustic-bot/internal/egress/wire"
)

const (
	// requestTimeout bounds reading a stream's request and connecting.
	requestTimeout = 30 * time.Second
)

// Serve answers the Host's streams on the tunnel conn, connecting each
// through d, until conn closes or ctx ends.
func Serve(ctx context.Context, conn net.Conn, d *Dialer) error {
	sess, err := yamux.Server(conn, wire.Yamux())
	if err != nil {
		conn.Close()
		return err
	}
	defer sess.Close()
	stop := context.AfterFunc(ctx, func() { sess.Close() })
	defer stop()
	for {
		st, err := sess.AcceptStreamWithContext(ctx)
		if err != nil {
			if ctx.Err() != nil || sess.IsClosed() {
				return nil
			}
			return err
		}
		go handle(ctx, st, d)
	}
}

// handle connects one stream to the destination it names.
func handle(ctx context.Context, st *yamux.Stream, d *Dialer) {
	_ = st.SetDeadline(time.Now().Add(requestTimeout))
	host, port, err := wire.ReadRequest(st)
	if err != nil {
		st.Close()
		return
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	dst, err := d.Dial(ctx, host, port)
	cancel()
	if err != nil {
		_ = wire.WriteReply(st, replyCode(err))
		st.Close()
		return
	}
	if err := wire.WriteReply(st, wire.Succeeded); err != nil {
		st.Close()
		dst.Close()
		return
	}
	_ = st.SetDeadline(time.Time{})
	wire.Pipe(st, dst)
}

// replyCode is the SOCKS5 reply for a failed Dial.
func replyCode(err error) byte {
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, ErrNotAllowed), errors.Is(err, ErrBlockedAddress):
		return wire.NotAllowed
	case errors.As(err, &dnsErr):
		return wire.HostUnreachable
	case errors.Is(err, syscall.ECONNREFUSED):
		return wire.ConnectionRefused
	case errors.Is(err, syscall.ENETUNREACH):
		return wire.NetworkUnreachable
	case errors.Is(err, syscall.EHOSTUNREACH):
		return wire.HostUnreachable
	case errors.Is(err, context.DeadlineExceeded):
		return wire.TTLExpired
	default:
		return wire.GeneralFailure
	}
}
