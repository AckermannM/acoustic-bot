package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/AckermannM/acoustic-bot/internal/egress/wire"
)

// CredentialFile is the file in the data directory that keeps the
// Egress's credential once it is paired.
const CredentialFile = "credential.json"

// ErrRevoked is returned when the Host refuses the Egress's credential:
// its owner revoked it, and it must be paired again.
var ErrRevoked = errors.New("egress: the Host refused the credential; the Egress was revoked, pair it again")

// ErrPairingRefused is returned when the Host refuses the pairing token.
var ErrPairingRefused = errors.New("egress: the Host refused the pairing token: it is wrong, used or expired; click Add egress for a new one")

// Config configures an Egress.
type Config struct {
	// URL is the Host's web address, e.g. https://music.example.org.
	URL string
	// PairingToken is the one-time token from Add egress. It is needed
	// only until the Egress has a credential.
	PairingToken string
	// DataDir keeps the credential.
	DataDir string
	// Dialer makes the connections the Host asks for.
	Dialer *Dialer
	// HTTPClient talks to the Host; http.DefaultClient if nil.
	HTTPClient *http.Client
	// RetryDelay is the first wait before reconnecting a lost tunnel; it
	// doubles up to a minute. One second if zero.
	RetryDelay time.Duration
	// Log reports the tunnel's state; slog.Default() if nil.
	Log *slog.Logger
}

// credential is what CredentialFile holds.
type credential struct {
	// Host is the URL the Egress was paired with.
	Host       string `json:"host"`
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Credential string `json:"credential"`
}

// Run pairs the Egress if it has no credential yet, then keeps its tunnel
// to the Host open, reconnecting when it drops, until ctx ends (nil) or
// the Host revokes it (ErrRevoked).
func Run(ctx context.Context, c Config) error {
	if c.Log == nil {
		c.Log = slog.Default()
	}
	if c.HTTPClient == nil {
		c.HTTPClient = http.DefaultClient
	}
	if c.RetryDelay <= 0 {
		c.RetryDelay = time.Second
	}
	cred, err := loadOrPair(ctx, c)
	if err != nil {
		return err
	}
	delay := c.RetryDelay
	for {
		start := time.Now()
		err := tunnel(ctx, c, cred)
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, ErrRevoked):
			return err
		}
		// A tunnel that stayed up a while starts the backoff afresh.
		if time.Since(start) > time.Minute {
			delay = c.RetryDelay
		}
		c.Log.Warn("tunnel to the Host lost; reconnecting", "err", err, "in", delay)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		delay = min(2*delay, time.Minute)
	}
}

// loadOrPair returns the credential kept in the data directory, or pairs
// with the token and keeps the credential it gets.
func loadOrPair(ctx context.Context, c Config) (credential, error) {
	path := filepath.Join(c.DataDir, CredentialFile)
	b, err := os.ReadFile(path)
	if err == nil {
		var cred credential
		if err := json.Unmarshal(b, &cred); err != nil || cred.Credential == "" {
			return credential{}, fmt.Errorf("egress: %s is damaged; delete it and pair again", path)
		}
		if cred.Host != hostURL(c.URL) {
			c.Log.Warn("paired with another Host URL; using the credential anyway", "paired", cred.Host, "url", hostURL(c.URL))
		}
		if c.PairingToken != "" {
			c.Log.Info("already paired; the pairing token isn't needed any more and can be removed", "egress", cred.Name)
		}
		return cred, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return credential{}, err
	}
	if c.PairingToken == "" {
		return credential{}, errors.New("egress: not paired yet: set ACOUSTIC_PAIRING_TOKEN to the token Add egress shows")
	}
	cred, err := pair(ctx, c)
	if err != nil {
		return credential{}, err
	}
	b, err = json.MarshalIndent(cred, "", "  ")
	if err != nil {
		return credential{}, err
	}
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return credential{}, err
	}
	if err := writeFileAtomic(path, b, 0o600); err != nil {
		return credential{}, fmt.Errorf("egress: keep the credential: %w", err)
	}
	c.Log.Info("paired with the Host", "egress", cred.Name, "id", cred.ID)
	return cred, nil
}

// pair exchanges the pairing token for a credential.
func pair(ctx context.Context, c Config) (credential, error) {
	body, err := json.Marshal(wire.Pairing{Token: strings.TrimSpace(c.PairingToken)})
	if err != nil {
		return credential{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hostURL(c.URL)+wire.PairPath, bytes.NewReader(body))
	if err != nil {
		return credential{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTPClient.Do(req)
	if err != nil {
		return credential{}, fmt.Errorf("egress: pair: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return credential{}, ErrPairingRefused
	case res.StatusCode != http.StatusCreated:
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return credential{}, fmt.Errorf("egress: pair: %s: %s", res.Status, bytes.TrimSpace(msg))
	}
	var p wire.Paired
	if err := json.NewDecoder(res.Body).Decode(&p); err != nil {
		return credential{}, fmt.Errorf("egress: pair: unexpected answer: %w", err)
	}
	if p.Credential == "" {
		return credential{}, errors.New("egress: pair: the Host sent no credential")
	}
	return credential{Host: hostURL(c.URL), ID: p.ID, Name: p.Name, Credential: p.Credential}, nil
}

// tunnel opens one tunnel and serves it until it drops.
func tunnel(ctx context.Context, c Config, cred credential) error {
	ws, res, err := websocket.Dial(ctx, hostURL(c.URL)+wire.TunnelPath, &websocket.DialOptions{
		HTTPClient: c.HTTPClient,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + cred.Credential}},
	})
	if res != nil && res.Body != nil {
		res.Body.Close()
	}
	if res != nil && res.StatusCode == http.StatusUnauthorized {
		return ErrRevoked
	}
	if err != nil {
		return err
	}
	ws.SetReadLimit(wire.MaxMessage)
	c.Log.Info("tunnel to the Host open", "egress", cred.Name)
	conn := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	return Serve(ctx, conn, c.Dialer)
}

// hostURL is the Host's URL without a trailing slash.
func hostURL(u string) string { return strings.TrimRight(strings.TrimSpace(u), "/") }

// writeFileAtomic writes b to path through a temporary file, so a crash
// never leaves half a credential.
func writeFileAtomic(path string, b []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".credential-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
