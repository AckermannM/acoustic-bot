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
	"strings"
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
	for _, s := range []struct {
		name string
		dst  *string
	}{
		{"ACOUSTIC_BOT_LISTEN", &cfg.Listen},
		{"ACOUSTIC_BOT_DATA_DIR", &cfg.DataDir},
		{"ACOUSTIC_BOT_SOURCE_URL", &cfg.SourceURL},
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
	if err := errors.Join(errs...); err != nil {
		return Config{}, err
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
	if u, err := url.Parse(c.SourceURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		errs = append(errs, fmt.Errorf("ACOUSTIC_BOT_SOURCE_URL must be an absolute http(s) URL, got %q", c.SourceURL))
	}
	return errors.Join(errs...)
}
