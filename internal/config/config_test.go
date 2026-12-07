package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/config"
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
