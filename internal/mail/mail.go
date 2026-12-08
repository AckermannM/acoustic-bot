// Package mail sends the Host's email over SMTP: invites, password
// resets and address confirmations (PRD 4.8).
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Security is how the connection to the SMTP server is protected. There
// is no plaintext option: credentials and reset links never travel in the
// clear.
type Security string

const (
	// STARTTLS connects in plaintext and upgrades before anything else,
	// usually on port 587.
	STARTTLS Security = "starttls"
	// ImplicitTLS speaks TLS from the start, usually on port 465.
	ImplicitTLS Security = "tls"
)

// Config is how the Host reaches its SMTP server.
type Config struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Security Security `json:"security"`
	Username string   `json:"username"`
	Password string   `json:"password"`
	// From is the sender, such as "acoustic-bot <bot@example.org>".
	From string `json:"from"`
}

// Enabled reports whether cfg names an SMTP server at all. A Host
// without one hides its email features.
func (c Config) Enabled() bool { return c.Host != "" }

// Validate says what is wrong with cfg, if anything.
func (c Config) Validate() error {
	var errs []error
	if c.Host == "" || strings.ContainsAny(c.Host, " /:\r\n") && net.ParseIP(c.Host) == nil {
		errs = append(errs, errors.New("give the SMTP server's host name"))
	}
	if c.Port < 1 || c.Port > 65535 {
		errs = append(errs, errors.New("the port is a number from 1 to 65535"))
	}
	if c.Security != STARTTLS && c.Security != ImplicitTLS {
		errs = append(errs, fmt.Errorf("security is %q or %q", STARTTLS, ImplicitTLS))
	}
	if _, err := mail.ParseAddress(c.From); err != nil {
		errs = append(errs, errors.New("the sender is an email address, such as acoustic-bot <bot@example.org>"))
	}
	if strings.ContainsAny(c.Username+c.Password, "\r\n") {
		errs = append(errs, errors.New("the credentials can't hold line breaks"))
	}
	return errors.Join(errs...)
}

// Message is one plain-text email to one recipient.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Sender sends a Message through the SMTP server cfg names.
type Sender interface {
	Send(ctx context.Context, cfg Config, m Message) error
}

// SMTP sends mail over SMTP.
type SMTP struct {
	// RootCAs, if set, are the only certificate authorities trusted; nil
	// means the system's.
	RootCAs *x509.CertPool
	// Timeout bounds one delivery; zero means 30 seconds.
	Timeout time.Duration
}

// Send delivers m through the server cfg names, over TLS from the start
// or after STARTTLS; a server that doesn't offer STARTTLS is refused.
func (s SMTP) Send(ctx context.Context, cfg Config, m Message) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return err
	}
	to, err := mail.ParseAddress(m.To)
	if err != nil {
		return fmt.Errorf("recipient: %w", err)
	}
	msg, err := compose(from, to, m, time.Now())
	if err != nil {
		return err
	}

	timeout := s.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	// net/smtp knows no context: the deadline, and closing the connection
	// when ctx ends, stand in for it.
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	tlsConfig := &tls.Config{ServerName: cfg.Host, RootCAs: s.RootCAs, MinVersion: tls.VersionTLS12}
	if cfg.Security == ImplicitTLS {
		tc := tls.Client(conn, tlsConfig)
		if err := tc.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("%w: %w", errTLS, err)
		}
		conn = tc
	}
	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		return err
	}
	defer c.Close()
	if cfg.Security == STARTTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the SMTP server doesn't offer STARTTLS")
		}
		if err := c.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("STARTTLS: %w: %w", errTLS, err)
		}
	}
	if cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)); err != nil {
			return fmt.Errorf("%w: %w", errSignIn, err)
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to.Address); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

var (
	errTLS    = errors.New("TLS")
	errSignIn = errors.New("sign in to the SMTP server")
)

// Explain says in a sentence why Send failed, for whoever set up SMTP,
// and keeps the error itself in brackets for the detail. An error it
// knows nothing more about comes back as it is.
func Explain(err error) string {
	var why string
	var dns *net.DNSError
	var op *net.OpError
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		why = "The SMTP host name " + dns.Name + " wasn't found: check the host."
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		why = "The SMTP server didn't answer in time: check the host and port, and that the Host may reach it."
	case errors.Is(err, syscall.ECONNREFUSED) && errors.As(err, &op) && op.Addr != nil:
		_, port, _ := net.SplitHostPort(op.Addr.String())
		why = "Nothing answers on port " + port + " of the SMTP host: check the port."
	case errors.Is(err, errTLS):
		why = "The secure connection to the SMTP server failed: check the security and port, and the server's certificate."
	case errors.Is(err, errSignIn):
		why = "The SMTP server refused the username or password."
	default:
		return err.Error()
	}
	return why + " (" + err.Error() + ")"
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// compose writes m as a MIME message: UTF-8 text, quoted-printable, its
// subject encoded so that no line break in it can start a header.
func compose(from, to *mail.Address, m Message, now time.Time) ([]byte, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	domain := from.Address[strings.LastIndexByte(from.Address, '@')+1:]
	subject := strings.Join(strings.Fields(m.Subject), " ")
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", from.String()},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + hex.EncodeToString(id) + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	body := strings.ReplaceAll(strings.ReplaceAll(m.Body, "\r\n", "\n"), "\n", "\r\n")
	if _, err := qp.Write([]byte(body)); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
