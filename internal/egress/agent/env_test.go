package agent_test

import (
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/egress/agent"
)

func env(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}
}

func TestTheEgressIsConfiguredFromTheEnvironment(t *testing.T) {
	c, err := agent.ConfigFromEnv(env(map[string]string{
		"ACOUSTIC_URL":           "https://music.example.org/",
		"ACOUSTIC_PAIRING_TOKEN": " token ",
		"ACOUSTIC_EGRESS_ALLOW":  "bandcamp.com",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.URL != "https://music.example.org" || c.PairingToken != "token" || c.DataDir != "/data" {
		t.Errorf("config = %+v", c)
	}
	if got := strings.Join(c.Dialer.Allow.Domains, ","); !strings.Contains(got, "youtube.com") || !strings.HasSuffix(got, ",bandcamp.com") {
		t.Errorf("allowlist = %s, want the default plus bandcamp.com", got)
	}

	c, err = agent.ConfigFromEnv(env(map[string]string{
		"ACOUSTIC_URL":             "https://music.example.org",
		"ACOUSTIC_EGRESS_DATA_DIR": "/var/lib/acoustic-bot-egress",
	}))
	if err != nil || c.DataDir != "/var/lib/acoustic-bot-egress" {
		t.Errorf("config = %+v, %v; want the data dir set", c, err)
	}
}

func TestTheEgressTalksToTheHostOverTLSOnly(t *testing.T) {
	for _, u := range []string{"", "http://music.example.org", "music.example.org", "https://", "ftp://music.example.org"} {
		if _, err := agent.ConfigFromEnv(env(map[string]string{"ACOUSTIC_URL": u})); err == nil {
			t.Errorf("ACOUSTIC_URL=%q accepted, want refused", u)
		}
	}
	// Except to a Host on the same machine, for trying it out.
	if _, err := agent.ConfigFromEnv(env(map[string]string{"ACOUSTIC_URL": "http://localhost:8080"})); err != nil {
		t.Errorf("http://localhost:8080: %v", err)
	}
}
