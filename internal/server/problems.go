package server

import (
	"context"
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
	// Card is the Host settings card that fixes it.
	Card card `json:"card"`
}

// card names a Host settings card by its element id in the web UI, which
// links to it.
type card string

// The Host settings cards that fix Host problems.
const (
	cardSMTP  card = "smtp"
	cardYtDlp card = "ytdlp"
)

// problemChecks finds every kind of Host problem. To add a kind, add its
// check here; the server log and the Health card pick it up.
var problemChecks = []func(a *api, ctx context.Context) ([]problem, error){
	(*api).forcedButUnusable,
	(*api).cantSolveChallenges,
}

// forcedButUnusable finds the Feature switches forced on whose feature
// can't work. One on only in the web UI is no Host problem, as the
// Features card says why it can't work.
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
			Card:    serving[sw.ID].setup.card,
		})
	}
	return out, nil
}

// cantSolveChallenges finds a yt-dlp in use that can't solve YouTube's JS
// challenges, so some links fail with HTTP 403. It counts only while a
// feature that runs yt-dlp is on.
func (a *api) cantSolveChallenges(ctx context.Context) ([]problem, error) {
	if a.o.YtDlp == nil {
		return nil, nil
	}
	lacks := a.o.YtDlp.SolverLacks()
	if len(lacks) == 0 {
		return nil, nil
	}
	for _, sw := range feature.All() {
		if serving[sw.ID].setup != ytdlpRuns {
			continue
		}
		on, err := a.features.On(ctx, sw.ID)
		if err != nil {
			return nil, err
		}
		if on {
			return []problem{{
				Kind:    "ytdlp-cannot-solve-challenges",
				Message: "yt-dlp can't solve YouTube's JS challenges, as " + lacks.String() + ", so some YouTube links fail with HTTP 403.",
				Card:    cardYtDlp,
			}}, nil
		}
	}
	return nil, nil
}

// lastProblems remembers the Host problems found last, so each is warned
// of once, as it starts.
type lastProblems struct {
	mu sync.Mutex
	// kinds holds the kinds of the problems found last.
	kinds map[string]bool
}

// started notes the problems there are now and returns those that
// weren't there last time.
func (l *lastProblems) started(ps []problem) []problem {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []problem
	now := make(map[string]bool, len(ps))
	for _, p := range ps {
		now[p.Kind] = true
		if !l.kinds[p.Kind] {
			out = append(out, p)
		}
	}
	l.kinds = now
	return out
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
	for _, p := range a.lastProblems.started(out) {
		a.o.Log.WarnContext(ctx, p.Message, "problem", p.Kind)
	}
	return out, nil
}

// recheckProblems works out the Host problems again after something may
// have started or ended one.
func (a *api) recheckProblems(ctx context.Context) {
	if _, err := a.problems(ctx); err != nil {
		a.o.Log.ErrorContext(ctx, "check Host problems", "err", err)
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
