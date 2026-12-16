package server_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/server"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

type problemBody struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Card    string `json:"card"`
}

const problemsPath = "/api/v1/settings/problems"

func (c *client) problems() []problemBody {
	c.t.Helper()
	res := c.do(http.MethodGet, problemsPath, "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("GET problems: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[[]problemBody](c.t, res)
}

// serverLog collects the warnings a Host logs.
type serverLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *serverLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

// warnings returns the messages of the warnings logged so far.
func (l *serverLog) warnings() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for line := range strings.Lines(l.buf.String()) {
		if msg, ok := strings.CutPrefix(strings.TrimSpace(line), "level=WARN msg="); ok {
			out = append(out, msg)
		}
	}
	return out
}

// newLoggedHost is newHostWith, keeping its server log.
func newLoggedHost(t *testing.T, edit func(*server.Options)) (*host, *serverLog) {
	t.Helper()
	l := &serverLog{}
	h := newHostWith(t, func(o *server.Options) {
		o.Log = slog.New(slog.NewTextHandler(l, &slog.HandlerOptions{
			ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
				if a.Key == slog.TimeKey {
					return slog.Attr{}
				}
				return a
			},
		}))
		edit(o)
	})
	return h, l
}

const resetForcedWithoutSMTP = `"Password reset by email is forced on by ACOUSTIC_BOT_PASSWORD_RESET_ENABLED, but SMTP isn't set up." problem=password-reset-forced-on`

func forcePasswordResetOn(o *server.Options) {
	o.Features[feature.PasswordReset] = feature.ForcedOn
}

func TestPasswordResetForcedOnWithoutSMTPIsAHostProblem(t *testing.T) {
	h, log := newLoggedHost(t, forcePasswordResetOn)
	if got := log.warnings(); len(got) != 1 || got[0] != resetForcedWithoutSMTP {
		t.Errorf("at startup, warned %q, want once %q", got, resetForcedWithoutSMTP)
	}
	want := problemBody{
		Kind:    "password-reset-forced-on",
		Message: "Password reset by email is forced on by ACOUSTIC_BOT_PASSWORD_RESET_ENABLED, but SMTP isn't set up.",
		Card:    "smtp",
	}
	if got := h.owner.problems(); len(got) != 1 || got[0] != want {
		t.Errorf("problems = %+v, want [%+v]", got, want)
	}
	h.owner.problems()
	if got := log.warnings(); len(got) != 1 {
		t.Errorf("while it lasts, warned %q, want only the first", got)
	}
}

func TestSavingSMTPClearsTheProblemAndClearingItBringsItBack(t *testing.T) {
	h, log := newLoggedHost(t, forcePasswordResetOn)
	h.setUpSMTP()
	if got := h.owner.problems(); len(got) != 0 {
		t.Errorf("with SMTP set up: problems = %+v, want none", got)
	}
	if res := h.owner.do(http.MethodDelete, "/api/v1/settings/smtp", ""); res.Code != http.StatusNoContent {
		t.Fatalf("clear SMTP: status = %d", res.Code)
	}
	if got := log.warnings(); len(got) != 2 || got[1] != resetForcedWithoutSMTP {
		t.Errorf("after clearing SMTP, warned %q, want the problem again, once", got)
	}
	if got := h.owner.problems(); len(got) != 1 || got[0].Card != "smtp" {
		t.Errorf("after clearing SMTP: problems = %+v, want the password reset one", got)
	}
	if got := log.warnings(); len(got) != 2 {
		t.Errorf("warned %q, want no repeat", got)
	}
}

func TestAMissingPublicURLIsNamed(t *testing.T) {
	h, _ := newLoggedHost(t, func(o *server.Options) {
		forcePasswordResetOn(o)
		o.PublicURL = ""
	})
	h.setUpSMTP()
	want := "Password reset by email is forced on by ACOUSTIC_BOT_PASSWORD_RESET_ENABLED, but ACOUSTIC_BOT_PUBLIC_URL isn't set."
	if got := h.owner.problems(); len(got) != 1 || got[0].Message != want {
		t.Errorf("problems = %+v, want %q", got, want)
	}
}

func TestASwitchOnOnlyInTheWebUIIsNoProblem(t *testing.T) {
	h, log := newLoggedHost(t, func(*server.Options) {})
	if got := h.owner.problems(); len(got) != 0 {
		t.Errorf("problems = %+v, want none", got)
	}
	h.owner.setFeature("password-reset", false)
	h.owner.setFeature("password-reset", true)
	if got := log.warnings(); len(got) != 0 {
		t.Errorf("warned %q, want nothing", got)
	}
}

func TestOnlyHostSettingsHoldersReadTheProblems(t *testing.T) {
	h, _ := newLoggedHost(t, forcePasswordResetOn)
	bob, bobUser := h.addUser("bob")
	if res := bob.do(http.MethodGet, problemsPath, ""); res.Code != http.StatusForbidden {
		t.Errorf("bob without edit Host settings: status = %d, want 403", res.Code)
	}
	h.grant(toUser(h.role("Admin"), bobUser))
	if got := bob.problems(); len(got) != 1 {
		t.Errorf("bob with edit Host settings: problems = %+v, want one", got)
	}
}

// brokenYtDlp is a yt-dlp that doesn't run.
type brokenYtDlp struct{}

func (brokenYtDlp) Status(context.Context) (ytdlp.Status, error) {
	return ytdlp.Status{Settings: ytdlp.Settings{Channel: ytdlp.Stable}}, nil
}

func (brokenYtDlp) Configure(context.Context, ytdlp.Settings) error { return nil }

func (brokenYtDlp) AfterUpdate(func(context.Context)) {}

func (brokenYtDlp) Runs() bool { return false }

func (brokenYtDlp) SolverLacks() ytdlp.Lacks { return nil }

func TestDownloadingForcedOnWhileYtDlpDoesntRunIsAHostProblem(t *testing.T) {
	const warning = `"Downloading links is forced on by ACOUSTIC_BOT_DOWNLOADS_ENABLED, but yt-dlp doesn't run." problem=downloads-forced-on`
	h, log := newLoggedHost(t, func(o *server.Options) {
		o.Features[feature.Downloads] = feature.ForcedOn
		o.YtDlp = brokenYtDlp{}
	})
	if got := log.warnings(); len(got) != 1 || got[0] != warning {
		t.Errorf("at startup, warned %q, want once %q", got, warning)
	}
	want := problemBody{
		Kind:    "downloads-forced-on",
		Message: "Downloading links is forced on by ACOUSTIC_BOT_DOWNLOADS_ENABLED, but yt-dlp doesn't run.",
		Card:    "ytdlp",
	}
	if got := h.owner.problems(); len(got) != 1 || got[0] != want {
		t.Errorf("problems = %+v, want [%+v]", got, want)
	}
	if got := log.warnings(); len(got) != 1 {
		t.Errorf("while it lasts, warned %q, want only the first", got)
	}

	// A yt-dlp that runs is no problem.
	h, _ = newLoggedHost(t, func(o *server.Options) { o.Features[feature.Downloads] = feature.ForcedOn })
	if got := h.owner.problems(); len(got) != 0 {
		t.Errorf("with yt-dlp running: problems = %+v, want none", got)
	}
}

// failingPyPI is fakePyPI whose yt-dlp, any of them, doesn't run while
// broken is set.
type failingPyPI struct {
	fakePyPI
	broken *atomic.Bool
}

func (p failingPyPI) Version(ctx context.Context, bin string) (string, error) {
	if p.broken.Load() {
		return "", errors.New("yt-dlp: not found")
	}
	return p.fakePyPI.Version(ctx, bin)
}

func TestAYtDlpUpdateEndsTheProblemSoItIsWarnedOfAgainIfItReturns(t *testing.T) {
	const warning = `"Streaming links is forced on by ACOUSTIC_BOT_STREAMING_ENABLED, but yt-dlp doesn't run." problem=streaming-forced-on`
	var broken atomic.Bool
	broken.Store(true)
	var updater *ytdlp.Updater
	_, log := newLoggedHost(t, func(o *server.Options) {
		o.Features[feature.Streaming] = feature.ForcedOn
		updater = ytdlp.NewUpdater(ytdlp.Options{
			Dir:   filepath.Join(t.TempDir(), "yt-dlp"),
			Env:   failingPyPI{broken: &broken},
			Store: o.Store.(ytdlp.Store),
			Log:   slog.New(slog.DiscardHandler),
		})
		updater.CheckInUse(t.Context())
		o.YtDlp = updater
	})
	if got := log.warnings(); len(got) != 1 || got[0] != warning {
		t.Fatalf("at startup, warned %q, want once %q", got, warning)
	}
	broken.Store(false)
	if r := updater.Update(t.Context()); r.Outcome != ytdlp.Updated {
		t.Fatalf("update = %+v, want updated", r)
	}
	// yt-dlp stops running again; the next update finds the problem
	// anew.
	broken.Store(true)
	updater.Update(t.Context())
	if got := log.warnings(); len(got) != 2 || got[1] != warning {
		t.Errorf("after the update ended it and it returned, warned %q, want it twice", got)
	}
}

// imageWithoutDeno is fakePyPI whose image yt-dlp finds no JS runtime;
// those it installs do. It counts the times yt-dlp runs.
type imageWithoutDeno struct {
	fakePyPI
	runs *atomic.Int32
}

func (p imageWithoutDeno) Version(ctx context.Context, bin string) (string, error) {
	p.runs.Add(1)
	return p.fakePyPI.Version(ctx, bin)
}

func (p imageWithoutDeno) Extract(ctx context.Context, bin, proxy string) (ytdlp.Extraction, error) {
	p.runs.Add(1)
	return p.fakePyPI.Extract(ctx, bin, proxy)
}

func (p imageWithoutDeno) Solver(ctx context.Context, bin string) (ytdlp.Solver, error) {
	p.runs.Add(1)
	s, err := p.fakePyPI.Solver(ctx, bin)
	if bin == "yt-dlp" {
		s.Runtimes = nil
	}
	return s, err
}

// newHostWithoutDeno is a Host whose image yt-dlp finds no JS runtime,
// checked as the Host starts, with its Updater and the yt-dlp runs.
func newHostWithoutDeno(t *testing.T, edit func(*server.Options)) (*host, *serverLog, *ytdlp.Updater, *atomic.Int32) {
	t.Helper()
	var runs atomic.Int32
	var updater *ytdlp.Updater
	h, log := newLoggedHost(t, func(o *server.Options) {
		updater = ytdlp.NewUpdater(ytdlp.Options{
			Dir:   filepath.Join(t.TempDir(), "yt-dlp"),
			Env:   imageWithoutDeno{runs: &runs},
			Store: o.Store.(ytdlp.Store),
			Log:   slog.New(slog.DiscardHandler),
		})
		updater.CheckInUse(t.Context())
		o.YtDlp = updater
		edit(o)
	})
	return h, log, updater, &runs
}

const cantSolve = `"yt-dlp can't solve YouTube's JS challenges, as it has no JS runtime, so some YouTube links fail with HTTP 403." problem=ytdlp-cannot-solve-challenges`

func TestAYtDlpThatCantSolveYouTubesChallengesIsAHostProblem(t *testing.T) {
	h, log, updater, _ := newHostWithoutDeno(t, func(*server.Options) {})
	if got := log.warnings(); len(got) != 1 || got[0] != cantSolve {
		t.Errorf("at startup, warned %q, want once %q", got, cantSolve)
	}
	want := problemBody{
		Kind:    "ytdlp-cannot-solve-challenges",
		Message: "yt-dlp can't solve YouTube's JS challenges, as it has no JS runtime, so some YouTube links fail with HTTP 403.",
		Card:    "ytdlp",
	}
	if got := h.owner.problems(); len(got) != 1 || got[0] != want {
		t.Errorf("problems = %+v, want [%+v]", got, want)
	}
	if got := log.warnings(); len(got) != 1 {
		t.Errorf("while it lasts, warned %q, want only the first", got)
	}

	if r := updater.Update(t.Context()); r.Outcome != ytdlp.Updated {
		t.Fatalf("update = %+v, want updated", r)
	}
	if got := h.owner.problems(); len(got) != 0 {
		t.Errorf("after an update to a yt-dlp with Deno: problems = %+v, want none", got)
	}
}

func TestTheChallengeProblemCountsOnlyWhileAYtDlpFeatureIsOn(t *testing.T) {
	h, log, _, _ := newHostWithoutDeno(t, func(*server.Options) {})
	h.owner.setFeature("streaming", false)
	if got := h.owner.problems(); len(got) != 1 {
		t.Errorf("with downloading on: problems = %+v, want the challenge one", got)
	}
	h.owner.setFeature("downloads", false)
	if got := h.owner.problems(); len(got) != 0 {
		t.Errorf("with both off: problems = %+v, want none", got)
	}
	h.owner.setFeature("streaming", true)
	if got := h.owner.problems(); len(got) != 1 {
		t.Errorf("with streaming on: problems = %+v, want the challenge one", got)
	}
	if got := log.warnings(); len(got) != 2 || got[1] != cantSolve {
		t.Errorf("warned %q, want it again once it counted again", got)
	}

	// Off when the Host starts, it isn't warned of.
	_, log, _, _ = newHostWithoutDeno(t, func(o *server.Options) {
		o.Features[feature.Streaming] = feature.ForcedOff
		o.Features[feature.Downloads] = feature.ForcedOff
	})
	if got := log.warnings(); len(got) != 0 {
		t.Errorf("with both forced off, warned %q, want nothing", got)
	}
}

func TestTheHealthCardDoesntRunYtDlp(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*server.Options)
	}{
		{"switched on", func(*server.Options) {}},
		{"forced on", func(o *server.Options) {
			o.Features[feature.Streaming] = feature.ForcedOn
			o.Features[feature.Downloads] = feature.ForcedOn
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, _, runs := newHostWithoutDeno(t, tc.edit)
			before := runs.Load()
			h.owner.problems()
			h.owner.problems()
			if got := runs.Load() - before; got != 0 {
				t.Errorf("yt-dlp ran %d times for the Health card, want none", got)
			}
		})
	}
}
