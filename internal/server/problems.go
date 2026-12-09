package server

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/AckermannM/acoustic-bot/internal/feature"
)

// problem is a Host problem: a condition that keeps the Host from doing
// something it should. It starts, lasts, and goes away when fixed.
type problem struct {
	// Kind names the problem, stable while it lasts, such as
	// "password-reset-forced-on".
	Kind string `json:"kind"`
	// Message says what is wrong, for people.
	Message string `json:"message"`
	// Card is the Host settings card that fixes it, such as "smtp".
	Card string `json:"card"`
}

// problemChecks finds every kind of Host problem. To add a kind, add its
// check here; the server log and the Health card pick it up.
var problemChecks = []func(a *api, ctx context.Context) ([]problem, error){
	(*api).forcedButUnusable,
}

// setup is what a feature needs from the Host besides its switch being
// on.
type setup struct {
	// missing says what of it is missing, "" if nothing.
	missing func(a *api, ctx context.Context) (string, error)
	// card is the Host settings card that supplies it.
	card string
}

// setups lists the features that need setup to work. A switch forced on
// while its feature misses some is a Host problem; one on only in the web
// UI is not, as the Features card says why it can't work.
var setups = map[feature.ID]setup{
	feature.PasswordReset: {missing: (*api).cantEmail, card: "smtp"},
	feature.Streaming:     {missing: (*api).cantRunYtDlp, card: "ytdlp"},
	feature.Downloads:     {missing: (*api).cantRunYtDlp, card: "ytdlp"},
}

// forcedButUnusable finds the Feature switches forced on whose feature
// can't work.
func (a *api) forcedButUnusable(ctx context.Context) ([]problem, error) {
	var out []problem
	for _, sw := range feature.All() {
		if a.o.Features[sw.ID] != feature.ForcedOn {
			continue
		}
		why, err := a.unusable(ctx, sw.ID)
		if err != nil {
			return nil, err
		}
		if why == "" {
			continue
		}
		out = append(out, problem{
			Kind:    sw.Key + "-forced-on",
			Message: strings.ToUpper(sw.Name[:1]) + sw.Name[1:] + " is forced on by " + sw.Env + ", but " + why + ".",
			Card:    setups[sw.ID].card,
		})
	}
	return out, nil
}

// problemLog warns in the server log once when a Host problem starts.
type problemLog struct {
	log *slog.Logger
	mu  sync.Mutex
	// lasting holds the kinds of the problems found last.
	lasting map[string]bool
}

// found notes the problems there are now and warns of those that
// started.
func (l *problemLog) found(ps []problem) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := make(map[string]bool, len(ps))
	for _, p := range ps {
		now[p.Kind] = true
		if !l.lasting[p.Kind] {
			l.log.Warn(p.Message, "problem", p.Kind)
		}
	}
	l.lasting = now
}

// problems works out the Host problems there are now, warning of those
// that started since the last time.
func (a *api) problems(ctx context.Context) ([]problem, error) {
	out := []problem{}
	for _, check := range problemChecks {
		ps, err := check(a, ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, ps...)
	}
	a.problemLog.found(out)
	return out, nil
}

// recheckProblems works out the Host problems again after something may
// have started or ended one.
func (a *api) recheckProblems(ctx context.Context) {
	if _, err := a.problems(ctx); err != nil {
		a.problemLog.log.ErrorContext(ctx, "check Host problems", "err", err)
	}
}

func (a *api) listProblems(w http.ResponseWriter, r *http.Request, _ *caller) {
	ps, err := a.problems(r.Context())
	if err != nil {
		internalError(w, r, "check Host problems", err)
		return
	}
	writeJSON(w, http.StatusOK, ps)
}

// changesSettings tells whether the route pattern saves or clears Host
// settings, which may start or end a Host problem.
func changesSettings(pattern string) bool {
	method, path, _ := strings.Cut(pattern, " ")
	return method != http.MethodGet && strings.HasPrefix(path, "/api/v1/settings/")
}

// rechecking runs h, then works out the Host problems again.
func (a *api) rechecking(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		a.recheckProblems(r.Context())
	})
}
