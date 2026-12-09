package config_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/config"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/mail"
)

func env(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := vars[k]
		return v, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := config.Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{
		Listen:    ":8080",
		DataDir:   "/data",
		SourceURL: "https://github.com/AckermannM/acoustic-bot",
	}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestLoadFromEnv(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{
		"ACOUSTIC_BOT_LISTEN":     "127.0.0.1:9000",
		"ACOUSTIC_BOT_DATA_DIR":   "/srv/bot",
		"ACOUSTIC_BOT_SOURCE_URL": "https://git.example.org/fork",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{Listen: "127.0.0.1:9000", DataDir: "/srv/bot", SourceURL: "https://git.example.org/fork"}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestLoadFromSecretFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source_url")
	if err := os.WriteFile(path, []byte("https://git.example.org/secret-fork\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(env(map[string]string{"ACOUSTIC_BOT_SOURCE_URL_FILE": path}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SourceURL != "https://git.example.org/secret-fork" {
		t.Errorf("SourceURL = %q", cfg.SourceURL)
	}
}

func TestLoadRejects(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	cases := map[string]map[string]string{
		"value and file both set": {
			"ACOUSTIC_BOT_SOURCE_URL":      "https://a.example",
			"ACOUSTIC_BOT_SOURCE_URL_FILE": missing,
		},
		"unreadable secret file": {"ACOUSTIC_BOT_SOURCE_URL_FILE": missing},
		"relative source URL":    {"ACOUSTIC_BOT_SOURCE_URL": "acoustic-bot"},
		"non-http source URL":    {"ACOUSTIC_BOT_SOURCE_URL": "ftp://example.org/src"},
		"empty data dir":         {"ACOUSTIC_BOT_DATA_DIR": ""},
	}
	for name, vars := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := config.Load(env(vars)); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestSMTPAndThePublicURLComeFromEnv(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{
		"ACOUSTIC_BOT_PUBLIC_URL":    "https://music.example.org/",
		"ACOUSTIC_BOT_SMTP_HOST":     "smtp.example.org",
		"ACOUSTIC_BOT_SMTP_USERNAME": "bot",
		"ACOUSTIC_BOT_SMTP_PASSWORD": "s3cret",
		"ACOUSTIC_BOT_SMTP_FROM":     "acoustic-bot <bot@example.org>",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PublicURL != "https://music.example.org" {
		t.Errorf("PublicURL = %q, want it without the trailing slash", cfg.PublicURL)
	}
	want := mail.Config{
		Host: "smtp.example.org", Port: 587, Security: mail.STARTTLS,
		Username: "bot", Password: "s3cret", From: "acoustic-bot <bot@example.org>",
	}
	if cfg.SMTP != want {
		t.Errorf("SMTP = %+v, want %+v", cfg.SMTP, want)
	}

	cfg, err = config.Load(env(map[string]string{
		"ACOUSTIC_BOT_SMTP_HOST":     "smtp.example.org",
		"ACOUSTIC_BOT_SMTP_SECURITY": "tls",
		"ACOUSTIC_BOT_SMTP_FROM":     "bot@example.org",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SMTP.Port != 465 || cfg.SMTP.Security != mail.ImplicitTLS {
		t.Errorf("implicit TLS: SMTP = %+v, want port 465", cfg.SMTP)
	}
}

func TestBadSMTPOrPublicURLSettingsAreRejected(t *testing.T) {
	smtp := func(extra map[string]string) map[string]string {
		vars := map[string]string{"ACOUSTIC_BOT_SMTP_HOST": "smtp.example.org", "ACOUSTIC_BOT_SMTP_FROM": "bot@example.org"}
		for k, v := range extra {
			vars[k] = v
		}
		return vars
	}
	cases := map[string]map[string]string{
		"relative public URL":     {"ACOUSTIC_BOT_PUBLIC_URL": "music.example.org"},
		"public URL with a query": {"ACOUSTIC_BOT_PUBLIC_URL": "https://music.example.org/?x=1"},
		"unknown security":        smtp(map[string]string{"ACOUSTIC_BOT_SMTP_SECURITY": "none"}),
		"port not a number":       smtp(map[string]string{"ACOUSTIC_BOT_SMTP_PORT": "smtp"}),
		"no sender":               smtp(map[string]string{"ACOUSTIC_BOT_SMTP_FROM": ""}),
	}
	for name, vars := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := config.Load(env(vars)); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestFeatureSwitchesAreForcedOnlyByTrueOrFalse(t *testing.T) {
	cases := map[string]feature.Force{
		"":      feature.Unforced,
		"true":  feature.ForcedOn,
		"TRUE":  feature.ForcedOn,
		"false": feature.ForcedOff,
		"False": feature.ForcedOff,
	}
	for v, want := range cases {
		cfg, err := config.Load(env(map[string]string{"ACOUSTIC_BOT_PASSWORD_RESET_ENABLED": v}))
		if err != nil {
			t.Fatalf("%q: %v", v, err)
		}
		if got := cfg.Features[feature.PasswordReset]; got != want {
			t.Errorf("%q: forced = %v, want %v", v, got, want)
		}
	}
	cfg, err := config.Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Features[feature.PasswordReset]; got != feature.Unforced {
		t.Errorf("unset: forced = %v, want unforced", got)
	}
	for _, v := range []string{"1", "0", "t", "yes", "disabled", " true"} {
		_, err := config.Load(env(map[string]string{"ACOUSTIC_BOT_PASSWORD_RESET_ENABLED": v}))
		if err == nil {
			t.Errorf("%q: expected an error", v)
			continue
		}
		if msg := err.Error(); !strings.Contains(msg, "ACOUSTIC_BOT_PASSWORD_RESET_ENABLED") || !strings.Contains(msg, strconv.Quote(v)) {
			t.Errorf("%q: error %q doesn't name the variable and the value", v, msg)
		}
	}
}
