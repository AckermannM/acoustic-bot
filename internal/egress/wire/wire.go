// Package wire is what the Host and an Egress say on each stream of their
// tunnel before the stream carries a connection's bytes: the Host names a
// destination, and the Egress answers whether it connected.
//
//	request: host length (1 byte), host, port (2 bytes, big-endian)
//	reply:   a SOCKS5 reply code (1 byte, RFC 1928 section 6)
//
// The tunnel itself is yamux over one binary WebSocket that the Egress
// dials to the Host's TunnelPath.
package wire

import (
	"encoding/binary"
	"errors"
	"io"

	"github.com/hashicorp/yamux"
)

// PairPath is the Host endpoint where an Egress exchanges its pairing
// token for a credential.
const PairPath = "/api/v1/egress/pair"

// TunnelPath is the Host endpoint an Egress opens its tunnel on, a
// WebSocket authenticated with "Authorization: Bearer <credential>".
const TunnelPath = "/api/v1/egress/tunnel"

// MaxMessage bounds one WebSocket message on the tunnel. yamux writes at
// most its receive window (256 KiB) of data in one frame.
const MaxMessage = 1 << 20

// Pairing is the request body of PairPath.
type Pairing struct {
	Token string `json:"token"`
}

// Paired is the response body of PairPath.
type Paired struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Credential string `json:"credential"`
}

// SOCKS5 reply codes an Egress answers with.
const (
	Succeeded          byte = 0x00
	GeneralFailure     byte = 0x01
	NotAllowed         byte = 0x02
	NetworkUnreachable byte = 0x03
	HostUnreachable    byte = 0x04
	ConnectionRefused  byte = 0x05
	TTLExpired         byte = 0x06
)

// WriteRequest asks for a connection to host:port.
func WriteRequest(w io.Writer, host string, port uint16) error {
	if host == "" || len(host) > 255 {
		return errors.New("wire: host must be 1 to 255 bytes")
	}
	b := make([]byte, 0, 1+len(host)+2)
	b = append(b, byte(len(host)))
	b = append(b, host...)
	b = binary.BigEndian.AppendUint16(b, port)
	_, err := w.Write(b)
	return err
}

// ReadRequest reads what WriteRequest wrote.
func ReadRequest(r io.Reader) (host string, port uint16, err error) {
	var n [1]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return "", 0, err
	}
	b := make([]byte, int(n[0])+2)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", 0, err
	}
	host = string(b[:n[0]])
	if host == "" {
		return "", 0, errors.New("wire: empty host")
	}
	return host, binary.BigEndian.Uint16(b[n[0]:]), nil
}

// WriteReply answers a request.
func WriteReply(w io.Writer, code byte) error {
	_, err := w.Write([]byte{code})
	return err
}

// ReadReply reads what WriteReply wrote.
func ReadReply(r io.Reader) (byte, error) {
	var b [1]byte
	_, err := io.ReadFull(r, b[:])
	return b[0], err
}

// Yamux returns the yamux settings both ends of a tunnel use: the default
// keepalive, which also keeps idle proxies such as Traefik from closing
// the WebSocket, and no logging of its own.
func Yamux() *yamux.Config {
	c := yamux.DefaultConfig()
	c.LogOutput = io.Discard
	return c
}
