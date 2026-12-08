package mail_test

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	acmail "github.com/AckermannM/acoustic-bot/internal/mail"
)

// smtpServer is an SMTP server in miniature, enough to receive one
// message: it offers STARTTLS (if starttls) and AUTH PLAIN.
type smtpServer struct {
	t        *testing.T
	ln       net.Listener
	cert     tls.Certificate
	starttls bool
	implicit bool

	mu sync.Mutex
	// commands are what the client sent, in order, AUTH lines included.
	commands []string
	// data is the message received after DATA.
	data string
	// tlsOnAuth reports whether AUTH came over TLS.
	tlsOnAuth bool
	done      chan struct{}
	ctx       context.Context
}

func newCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

// startSMTP runs a server; implicit wraps the connection in TLS from the
// start, starttls offers STARTTLS. It returns the server and a sender that
// trusts its certificate.
func startSMTP(t *testing.T, implicit, starttls bool) (*smtpServer, acmail.SMTP, acmail.Config) {
	t.Helper()
	cert, pool := newCert(t)
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s := &smtpServer{t: t, ctx: t.Context(), ln: ln, cert: cert, starttls: starttls, implicit: implicit, done: make(chan struct{})}
	go s.serve()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(port)
	security := acmail.STARTTLS
	if implicit {
		security = acmail.ImplicitTLS
	}
	cfg := acmail.Config{
		Host: host, Port: p, Security: security,
		Username: "bot", Password: "s3cret",
		From: "acoustic-bot <bot@example.org>",
	}
	return s, acmail.SMTP{RootCAs: pool, Timeout: 5 * time.Second}, cfg
}

func (s *smtpServer) serve() {
	defer close(s.done)
	conn, err := s.ln.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	c := conn
	isTLS := false
	if s.implicit {
		tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{s.cert}})
		if tc.HandshakeContext(s.ctx) != nil {
			return
		}
		c, isTLS = tc, true
	}
	r := bufio.NewReader(c)
	w := func(line string) { _, _ = io.WriteString(c, line+"\r\n") }
	w("220 localhost ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.mu.Lock()
		s.commands = append(s.commands, line)
		s.mu.Unlock()
		verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		switch verb {
		case "EHLO":
			w("250-localhost")
			if s.starttls && !isTLS {
				w("250-STARTTLS")
			}
			w("250 AUTH PLAIN")
		case "STARTTLS":
			w("220 go ahead")
			tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{s.cert}})
			if tc.HandshakeContext(s.ctx) != nil {
				return
			}
			c, isTLS = tc, true
			r = bufio.NewReader(c)
		case "AUTH":
			s.mu.Lock()
			s.tlsOnAuth = isTLS
			s.mu.Unlock()
			// AUTH PLAIN <base64 of "\x00bot\x00s3cret">
			if f := strings.Fields(line); len(f) == 3 && f[2] == base64.StdEncoding.EncodeToString([]byte("\x00bot\x00s3cret")) {
				w("235 ok")
			} else {
				w("535 5.7.8 authentication failed")
			}
		case "MAIL", "RCPT", "RSET", "NOOP":
			w("250 ok")
		case "DATA":
			w("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(strings.TrimPrefix(l, "."))
			}
			s.mu.Lock()
			s.data = b.String()
			s.mu.Unlock()
			w("250 queued")
		case "QUIT":
			w("221 bye")
			return
		default:
			w("502 unknown")
		}
	}
}

func (s *smtpServer) wait() {
	s.t.Helper()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		s.t.Fatal("the SMTP session didn't end")
	}
}

func (s *smtpServer) sent(prefix string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, c := range s.commands {
		if strings.HasPrefix(strings.ToUpper(c), prefix) {
			out = append(out, c)
		}
	}
	return out
}

// parsed is the received message, parsed.
func (s *smtpServer) parsed() *mail.Message {
	s.t.Helper()
	s.mu.Lock()
	data := s.data
	s.mu.Unlock()
	m, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		s.t.Fatalf("parse %q: %v", data, err)
	}
	return m
}

func body(t *testing.T, m *mail.Message) string {
	t.Helper()
	r := m.Body
	if strings.EqualFold(m.Header.Get("Content-Transfer-Encoding"), "quoted-printable") {
		r = quotedprintable.NewReader(r)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAMessageIsSentOverImplicitTLSWithCredentials(t *testing.T) {
	srv, sender, cfg := startSMTP(t, true, false)

	err := sender.Send(t.Context(), cfg, acmail.Message{
		To: "dave@example.org", Subject: "Reset your password – acoustic-bot", Body: "Open this link:\nhttps://music.example.org/reset-password#abc\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.wait()

	if !srv.tlsOnAuth {
		t.Error("credentials were sent without TLS")
	}
	auth := srv.sent("AUTH")
	if len(auth) != 1 {
		t.Fatalf("AUTH commands = %v, want one", auth)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth[0], "AUTH PLAIN "))
	if string(raw) != "\x00bot\x00s3cret" {
		t.Errorf("AUTH PLAIN = %q, want bot/s3cret", raw)
	}
	if got := srv.sent("MAIL FROM"); len(got) != 1 || !strings.Contains(got[0], "<bot@example.org>") {
		t.Errorf("MAIL FROM = %v, want bot@example.org", got)
	}
	if got := srv.sent("RCPT TO"); len(got) != 1 || !strings.Contains(got[0], "<dave@example.org>") {
		t.Errorf("RCPT TO = %v, want dave@example.org", got)
	}

	m := srv.parsed()
	dec := new(mime.WordDecoder)
	subject, err := dec.DecodeHeader(m.Header.Get("Subject"))
	if err != nil || subject != "Reset your password – acoustic-bot" {
		t.Errorf("Subject = %q (%v)", subject, err)
	}
	if from, err := m.Header.AddressList("From"); err != nil || from[0].Address != "bot@example.org" {
		t.Errorf("From = %v (%v)", from, err)
	}
	if to, err := m.Header.AddressList("To"); err != nil || to[0].Address != "dave@example.org" {
		t.Errorf("To = %v (%v)", to, err)
	}
	if _, err := m.Header.Date(); err != nil {
		t.Errorf("Date: %v", err)
	}
	if !strings.Contains(body(t, m), "https://music.example.org/reset-password#abc") {
		t.Error("the body lost the link")
	}
}

func TestAMessageIsSentAfterSTARTTLS(t *testing.T) {
	srv, sender, cfg := startSMTP(t, false, true)

	if err := sender.Send(t.Context(), cfg, acmail.Message{To: "dave@example.org", Subject: "Test", Body: "Hello"}); err != nil {
		t.Fatal(err)
	}
	srv.wait()

	if len(srv.sent("STARTTLS")) != 1 {
		t.Error("the client didn't upgrade with STARTTLS")
	}
	if !srv.tlsOnAuth {
		t.Error("credentials were sent without TLS")
	}
	if got := body(t, srv.parsed()); !strings.Contains(got, "Hello") {
		t.Errorf("body = %q", got)
	}
}

func TestAServerWithoutSTARTTLSIsRefusedBeforeCredentials(t *testing.T) {
	srv, sender, cfg := startSMTP(t, false, false)

	err := sender.Send(t.Context(), cfg, acmail.Message{To: "dave@example.org", Subject: "Test", Body: "Hello"})
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("err = %v, want a refusal naming STARTTLS", err)
	}
	if got := srv.sent("AUTH"); len(got) != 0 {
		t.Errorf("sent %v over plaintext", got)
	}
	if got := srv.sent("MAIL"); len(got) != 0 {
		t.Errorf("sent %v over plaintext", got)
	}
}

func TestALineBreakInTheSubjectCantAddAHeader(t *testing.T) {
	srv, sender, cfg := startSMTP(t, true, false)

	err := sender.Send(t.Context(), cfg, acmail.Message{To: "dave@example.org", Subject: "Hi\r\nBcc: eve@example.org", Body: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	srv.wait()

	if bcc := srv.parsed().Header.Get("Bcc"); bcc != "" {
		t.Errorf("Bcc = %q, want none", bcc)
	}
	if got := srv.sent("RCPT"); len(got) != 1 {
		t.Errorf("RCPT = %v, want dave alone", got)
	}
}

func TestAFailedSendIsExplainedWithItsDetail(t *testing.T) {
	send := func(t *testing.T, sender acmail.SMTP, cfg acmail.Config) error {
		t.Helper()
		err := sender.Send(t.Context(), cfg, acmail.Message{To: "dave@example.org", Subject: "Test", Body: "Hello"})
		if err == nil {
			t.Fatal("sent, want an error")
		}
		return err
	}
	check := func(t *testing.T, err error, want ...string) {
		t.Helper()
		got := acmail.Explain(err)
		for _, w := range append(want, err.Error()) {
			if !strings.Contains(got, w) {
				t.Errorf("Explain = %q, want it to hold %q", got, w)
			}
		}
	}

	t.Run("wrong password", func(t *testing.T) {
		_, sender, cfg := startSMTP(t, true, false)
		cfg.Password = "wrong"
		check(t, send(t, sender, cfg), "refused the username or password")
	})
	t.Run("nothing listening", func(t *testing.T) {
		_, sender, cfg := startSMTP(t, true, false)
		ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		cfg.Port = ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		check(t, send(t, sender, cfg), "Nothing answers on port "+strconv.Itoa(cfg.Port))
	})
	t.Run("untrusted certificate", func(t *testing.T) {
		_, _, cfg := startSMTP(t, true, false)
		check(t, send(t, acmail.SMTP{Timeout: 5 * time.Second}, cfg), "TLS")
	})
	t.Run("unknown host name", func(t *testing.T) {
		err := &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "smtp.example.invalid", IsNotFound: true}}
		check(t, err, "The SMTP host name smtp.example.invalid wasn't found")
	})
	t.Run("no answer in time", func(t *testing.T) {
		check(t, fmt.Errorf("dial: %w", context.DeadlineExceeded), "didn't answer in time")
	})
	t.Run("anything else", func(t *testing.T) {
		if got := acmail.Explain(errors.New("452 mailbox full")); got != "452 mailbox full" {
			t.Errorf("Explain = %q, want the error as it is", got)
		}
	})
}
