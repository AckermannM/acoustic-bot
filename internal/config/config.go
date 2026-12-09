// Package config loads the Host's configuration from environment variables.
//
// Every setting NAME can instead be given as NAME_FILE, the path of a file
// holding the value. That is how Docker and Compose secrets are mounted.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/mail"
)

// DefaultSourceURL is where the unmodified source code lives. A Host running
// modified code must point ACOUSTIC_BOT_SOURCE_URL at its own source
// (AGPL-3.0 §13, ADR-0001). web/src/App.svelte falls back to the same URL
// while the API is unreachable.
const DefaultSourceURL = "https://github.com/AckermannM/acoustic-bot"

// Config is the Host's configuration.
type Config struct {
	// Listen is the address the HTTP server binds to.
	Listen string
	// DataDir is the one data volume that holds all state.
	DataDir string
	// SourceURL is the source-code link the web UI and chat show.
	SourceURL string
	// PublicURL is where people reach the web UI, such as
	// https://music.example.org, without a trailing slash. Links sent by
	// email or in chat start with it; "" means the Host can't build them.
	PublicURL string
	// SMTP pre-fills the Host's SMTP settings until an Owner saves their
	// own. Host "" means none.
	SMTP mail.Config
	// Features is what ACOUSTIC_BOT_<FEATURE>_ENABLED force, per Feature
	// switch.
	Features feature.Overrides
}

// Load reads the configuration through lookup, which has the signature of
// os.LookupEnv.
func Load(lookup func(string) (string, bool)) (Config, error) {
	cfg := Config{
		Listen:    ":8080",
		DataDir:   "/data",
		SourceURL: DefaultSourceURL,
	}
	var errs []error
	var smtpPort, smtpSecurity string
	for _, s := range []struct {
		name string
		dst  *string
	}{
		{"ACOUSTIC_BOT_LISTEN", &cfg.Listen},
		{"ACOUSTIC_BOT_DATA_DIR", &cfg.DataDir},
		{"ACOUSTIC_BOT_SOURCE_URL", &cfg.SourceURL},
		{"ACOUSTIC_BOT_PUBLIC_URL", &cfg.PublicURL},
		{"ACOUSTIC_BOT_SMTP_HOST", &cfg.SMTP.Host},
		{"ACOUSTIC_BOT_SMTP_PORT", &smtpPort},
		{"ACOUSTIC_BOT_SMTP_SECURITY", &smtpSecurity},
		{"ACOUSTIC_BOT_SMTP_USERNAME", &cfg.SMTP.Username},
		{"ACOUSTIC_BOT_SMTP_PASSWORD", &cfg.SMTP.Password},
		{"ACOUSTIC_BOT_SMTP_FROM", &cfg.SMTP.From},
	} {
		v, ok, err := setting(lookup, s.name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if ok {
			*s.dst = v
		}
	}
	for _, sw := range feature.All() {
		v, _, err := setting(lookup, sw.Env)
		if err == nil {
			cfg.Features[sw.ID], err = feature.ParseForce(sw.Env, v)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return Config{}, err
	}
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	if cfg.SMTP.Host != "" {
		if err := fillSMTP(&cfg.SMTP, smtpPort, smtpSecurity); err != nil {
			return Config{}, err
		}
	}
	return cfg, cfg.validate()
}

// setting returns the value of name, read from name or from the file that
// name_FILE points at.
func setting(lookup func(string) (string, bool), name string) (string, bool, error) {
	v, ok := lookup(name)
	path, fromFile := lookup(name + "_FILE")
	switch {
	case ok && fromFile:
		return "", false, fmt.Errorf("%s and %s_FILE are both set; use one", name, name)
	case fromFile:
		b, err := os.ReadFile(path)
		if err != nil {
			return "", false, fmt.Errorf("%s_FILE: %w", name, err)
		}
		return strings.TrimRight(string(b), "\r\n"), true, nil
	default:
		return v, ok, nil
	}
}

func (c Config) validate() error {
	var errs []error
	if c.Listen == "" {
		errs = append(errs, errors.New("ACOUSTIC_BOT_LISTEN must not be empty"))
	}
	if c.DataDir == "" {
		errs = append(errs, errors.New("ACOUSTIC_BOT_DATA_DIR must not be empty"))
	}
	if !absoluteHTTP(c.SourceURL) {
		errs = append(errs, fmt.Errorf("ACOUSTIC_BOT_SOURCE_URL must be an absolute http(s) URL, got %q", c.SourceURL))
	}
	if c.PublicURL != "" {
		if u, err := url.Parse(c.PublicURL); err != nil || !absoluteHTTP(c.PublicURL) || u.RawQuery != "" || u.Fragment != "" {
			errs = append(errs, fmt.Errorf("ACOUSTIC_BOT_PUBLIC_URL must be the web UI's absolute http(s) URL, such as https://music.example.org, got %q", c.PublicURL))
		}
	}
	if c.SMTP.Enabled() {
		if err := c.SMTP.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("ACOUSTIC_BOT_SMTP_*: %w", err))
		}
	}
	return errors.Join(errs...)
}

func absoluteHTTP(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// fillSMTP sets the security, STARTTLS unless given, and the port, the
// usual one for the security unless given.
func fillSMTP(c *mail.Config, port, security string) error {
	c.Security = mail.STARTTLS
	if security != "" {
		c.Security = mail.Security(strings.ToLower(security))
	}
	switch {
	case port != "":
		p, err := strconv.Atoi(port)
		if err != nil {
			return fmt.Errorf("ACOUSTIC_BOT_SMTP_PORT must be a number, got %q", port)
		}
		c.Port = p
	case c.Security == mail.ImplicitTLS:
		c.Port = 465
	default:
		c.Port = 587
	}
	return nil
}
