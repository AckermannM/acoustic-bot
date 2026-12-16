package server_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/server"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// fakePyPI stands in for pip and yt-dlp: the image has 2026.12.6, PyPI
// 2026.12.7 on stable, and an install writes its version as its yt-dlp.
type fakePyPI struct{}

func (fakePyPI) Install(_ context.Context, venv string, _ ytdlp.Channel) error {
	if err := os.MkdirAll(filepath.Join(venv, "bin"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(venv, "bin", "yt-dlp"), []byte("2026.12.7"), 0o755)
}

func (fakePyPI) Version(_ context.Context, bin string) (string, error) {
	if bin == "yt-dlp" {
		return "2026.12.6", nil
	}
	b, err := os.ReadFile(bin)
	return string(b), err
}

func (fakePyPI) Extract(context.Context, string, string) (ytdlp.Extraction, error) {
	return ytdlp.Extraction{Title: "Me at the zoo"}, nil
}

// Solver says every yt-dlp has Deno and the solver scripts it pins.
func (fakePyPI) Solver(context.Context, string) (ytdlp.Solver, error) {
	return ytdlp.Solver{Runtimes: []string{"deno-2.7.4"}, Scripts: "0.9.0", Pinned: "0.9.0"}, nil
}

// newYtDlp is the Host's yt-dlp Updater on db, with fakePyPI; features
// tells whether the Egress Feature switch is on.
func newYtDlp(t *testing.T, db server.Store, hub *egress.Hub, features feature.Check) *ytdlp.Updater {
	t.Helper()
	s, ok := db.(interface {
		ytdlp.Store
		egress.Store
	})
	if !ok {
		t.Fatalf("%T can't keep yt-dlp's settings", db)
	}
	u := ytdlp.NewUpdater(ytdlp.Options{
		Dir:      filepath.Join(t.TempDir(), "yt-dlp"),
		Env:      fakePyPI{},
		Store:    s,
		Router:   egress.NewRouter(egress.RouterOptions{Store: s, Hub: hub, Features: features}).Routes(),
		Features: features,
		Log:      slog.New(slog.DiscardHandler),
	})
	// As the Host does when it starts.
	u.CheckInUse(t.Context())
	return u
}

type ytdlpBody struct {
	Version    string `json:"version"`
	Channel    string `json:"channel"`
	EgressID   *int64 `json:"egressId"`
	LastUpdate *struct {
		At      time.Time `json:"at"`
		Channel string    `json:"channel"`
		Outcome string    `json:"outcome"`
		From    string    `json:"from"`
		To      string    `json:"to"`
		Message string    `json:"message"`
	} `json:"lastUpdate"`
}

func (c *client) ytdlp() ytdlpBody {
	c.t.Helper()
	res := c.do(http.MethodGet, "/api/v1/settings/ytdlp", "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("GET yt-dlp: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[ytdlpBody](c.t, res)
}

func TestOwnersSeeTheYtDlpVersionAndTheLastUpdate(t *testing.T) {
	h := newHost(t)
	got := h.owner.ytdlp()
	if got.Version != "2026.12.6" || got.Channel != "stable" || got.EgressID != nil || got.LastUpdate != nil {
		t.Errorf("before any update = %+v, want the image's 2026.12.6 on stable, no Egress, no update", got)
	}

	h.o.YtDlp.(*ytdlp.Updater).Update(t.Context())
	got = h.owner.ytdlp()
	if got.Version != "2026.12.7" {
		t.Errorf("version = %q, want 2026.12.7", got.Version)
	}
	if u := got.LastUpdate; u == nil || u.Outcome != "updated" || u.From != "2026.12.6" || u.To != "2026.12.7" || u.Message == "" || time.Since(u.At) > time.Minute {
		t.Errorf("last update = %+v, want updated from 2026.12.6 to 2026.12.7 just now, with a message", u)
	}
}

func TestAnOwnerPicksTheYtDlpChannelAndTheEgressForTheCheck(t *testing.T) {
	h := newHost(t)
	e := h.owner.pairOffline("Home")
	res := h.owner.do(http.MethodPut, "/api/v1/settings/ytdlp", fmt.Sprintf(`{"channel":"nightly","egressId":%d}`, e.ID))
	if res.Code != http.StatusOK {
		t.Fatalf("PUT: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[ytdlpBody](t, res); got.Channel != "nightly" || got.EgressID == nil || *got.EgressID != e.ID {
		t.Errorf("PUT answered %+v, want nightly through Egress %d", got, e.ID)
	}
	if got := h.owner.ytdlp(); got.Channel != "nightly" || got.EgressID == nil || *got.EgressID != e.ID {
		t.Errorf("settings = %+v, want nightly through Egress %d", got, e.ID)
	}

	for _, bad := range []string{`{"channel":"beta"}`, `{"channel":"stable","egressId":4242}`} {
		if res := h.owner.do(http.MethodPut, "/api/v1/settings/ytdlp", bad); res.Code != http.StatusBadRequest {
			t.Errorf("PUT %s: status = %d, want 400", bad, res.Code)
		}
	}

	if res := h.owner.do(http.MethodPut, "/api/v1/settings/ytdlp", `{"channel":"stable","egressId":null}`); res.Code != http.StatusOK {
		t.Fatalf("PUT back to stable: status = %d, body %s", res.Code, res.Body)
	}
	if got := h.owner.ytdlp(); got.Channel != "stable" || got.EgressID != nil {
		t.Errorf("settings = %+v, want stable, no Egress", got)
	}
}

// An Owner sees every Egress, but the check uses one only if they paired
// it or it is shared with them.
func TestAnOwnerPicksOnlyAnEgressTheyMayUseForTheCheck(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Admin"), bobUser))
	e := bob.pairOffline("Bob's")
	pick := fmt.Sprintf(`{"channel":"stable","egressId":%d}`, e.ID)
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/ytdlp", pick); res.Code != http.StatusBadRequest {
		t.Errorf("pick bob's unshared Egress: status = %d, want 400", res.Code)
	}
	if res := bob.do(http.MethodPost, fmt.Sprintf("/api/v1/egresses/%d/shares", e.ID), `{"username":"alice"}`); res.Code != http.StatusCreated && res.Code != http.StatusOK {
		t.Fatalf("share: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/ytdlp", pick); res.Code != http.StatusOK {
		t.Errorf("pick bob's shared Egress: status = %d, body %s", res.Code, res.Body)
	}
}

func TestOnlyOwnersSeeAndChangeYtDlpUpdates(t *testing.T) {
	h := newHost(t)
	admin, adminUser := h.addUser("bob")
	h.grant(toUser(h.role("Admin"), adminUser))
	if res := admin.do(http.MethodGet, "/api/v1/settings/ytdlp", ""); res.Code != http.StatusForbidden {
		t.Errorf("an Admin who isn't an Owner reads: status = %d, want 403", res.Code)
	}
	if res := admin.do(http.MethodPut, "/api/v1/settings/ytdlp", `{"channel":"nightly"}`); res.Code != http.StatusForbidden {
		t.Errorf("an Admin who isn't an Owner changes: status = %d, want 403", res.Code)
	}
	if got := h.owner.ytdlp(); got.Channel != "stable" {
		t.Errorf("channel = %q, want stable unchanged", got.Channel)
	}
}
