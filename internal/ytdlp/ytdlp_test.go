package ytdlp_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/egress/agent"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// pypi stands in for Python, pip and yt-dlp. The image's yt-dlp is
// "yt-dlp" on the PATH; an install writes a "yt-dlp" whose contents are
// its version into the venv; the check fails for the versions in broken,
// and logs warns's warnings for the versions there. Every yt-dlp has a
// working challenge solver but those in solvers, by program (the image's
// "yt-dlp", or a venv's path with links resolved).
type pypi struct {
	mu      sync.Mutex
	image   string
	latest  map[ytdlp.Channel]string
	broken  map[string]string
	warns   map[string][]string
	solvers map[string]ytdlp.Solver
	down    bool
	checked []check
	// installed is what the yt-dlp of each install has to solve
	// challenges with, if not fineSolver.
	installed *ytdlp.Solver
	// unreadable are the programs whose yt-dlp -v says nothing of what
	// they solve challenges with.
	unreadable map[string]bool
	// lookedAt counts the solver checks.
	lookedAt int
}

// fineSolver is what yt-dlp 2026.12.6 has in the image.
var fineSolver = ytdlp.Solver{Runtimes: []string{"deno-2.7.4"}, Scripts: "0.9.0", Pinned: "0.9.0"}

type check struct{ version, proxy string }

func newPyPI(image string) *pypi {
	return &pypi{
		image:      image,
		latest:     map[ytdlp.Channel]string{ytdlp.Stable: image, ytdlp.Nightly: image},
		broken:     map[string]string{},
		warns:      map[string][]string{},
		solvers:    map[string]ytdlp.Solver{},
		unreadable: map[string]bool{},
	}
}

func (p *pypi) release(ch ytdlp.Channel, version string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.latest[ch] = version
}

func (p *pypi) Install(_ context.Context, venv string, ch ytdlp.Channel) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down {
		return errors.New("pip: could not reach PyPI")
	}
	if err := os.MkdirAll(filepath.Join(venv, "bin"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(venv, "bin", "yt-dlp"), []byte(p.latest[ch]), 0o755)
}

func (p *pypi) Version(_ context.Context, bin string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if bin == "yt-dlp" {
		return p.image, nil
	}
	b, err := os.ReadFile(bin)
	return string(b), err
}

func (p *pypi) Extract(ctx context.Context, bin, proxy string) (ytdlp.Extraction, error) {
	v, err := p.Version(ctx, bin)
	if err != nil {
		return ytdlp.Extraction{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.checked = append(p.checked, check{v, proxy})
	if msg, ok := p.broken[v]; ok {
		return ytdlp.Extraction{}, errors.New(msg)
	}
	return ytdlp.Extraction{Title: "Me at the zoo", Warnings: p.warns[v]}, nil
}

func (p *pypi) Solver(_ context.Context, bin string) (ytdlp.Solver, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lookedAt++
	if p.unreadable[program(bin)] {
		return ytdlp.Solver{}, errors.New("yt-dlp -v didn't say what it found")
	}
	if s, ok := p.solvers[program(bin)]; ok {
		return s, nil
	}
	if p.installed != nil && bin != "yt-dlp" {
		return *p.installed, nil
	}
	return fineSolver, nil
}

// program is bin with links resolved, which tells one venv's yt-dlp from
// another's.
func program(bin string) string {
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		return real
	}
	return bin
}

// withoutSolver has the yt-dlp in use lack what s lacks.
func (h *host) withoutSolver(s ytdlp.Solver) {
	h.pypi.mu.Lock()
	defer h.pypi.mu.Unlock()
	h.pypi.solvers[program(h.updater.Bin())] = s
}

// solverChecks is how many times a yt-dlp was asked what it solves
// challenges with.
func (p *pypi) solverChecks() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lookedAt
}

func (p *pypi) setDown(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = down
}

func (p *pypi) checks() []check {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]check(nil), p.checked...)
}

// host is a Host's database, Egress Hub and Router, and its yt-dlp
// Updater on a data directory of its own.
type host struct {
	t   *testing.T
	db  *store.Store
	hub *egress.Hub
	// switches are the Host's Feature switches.
	switches *feature.Switches
	pypi     *pypi
	updater  *ytdlp.Updater
	dir      string
	clock    *clock
	owner    int64
}

func newHost(t *testing.T) *host {
	t.Helper()
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	hub := egress.NewHub(egress.Options{})
	if err := hub.ListenProxy(t.Context(), "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Close)
	u, err := db.CreateFirstOwner(t.Context(), "alice", "h", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	h := &host{
		t: t, db: db, hub: hub, switches: feature.New(db, feature.Overrides{}), pypi: newPyPI("2026.12.6"),
		dir: filepath.Join(t.TempDir(), "yt-dlp"), clock: &clock{t: time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)},
		owner: u.ID,
	}
	h.updater = h.newUpdater()
	return h
}

func (h *host) newUpdater() *ytdlp.Updater {
	return ytdlp.NewUpdater(ytdlp.Options{
		Dir:   h.dir,
		Env:   h.pypi,
		Store: h.db,
		Router: egress.NewRouter(egress.RouterOptions{
			Store: h.db, Hub: h.hub, Features: h.switches.On,
		}).Routes(),
		Features: h.switches.On,
		Now:      h.clock.now,
		Log:      slog.New(slog.DiscardHandler),
		// Run looks whether an update is due every millisecond.
		FirstCheck: time.Millisecond,
		Every:      time.Millisecond,
	})
}

// clock is the time the Updater sees, moved on by tests.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
	return c.t
}

// run runs the Updater's schedule until the test ends.
func (h *host) run() {
	ctx, cancel := context.WithCancel(h.t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.updater.Run(ctx)
	}()
	h.t.Cleanup(func() {
		cancel()
		<-done
	})
}

// lastAt waits until the last update ran at at, or fails the test.
func (h *host) lastAt(at time.Time) ytdlp.Result {
	h.t.Helper()
	return h.waitLast(func(r ytdlp.Result) bool { return r.At.Equal(at) }, fmt.Sprintf("an update at %v", at))
}

// waitLast waits until the last update is as ok wants, or fails the test.
func (h *host) waitLast(ok func(ytdlp.Result) bool, want string) ytdlp.Result {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if st := h.status(); st.Last != nil && ok(*st.Last) {
			return *st.Last
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s", want)
		}
		time.Sleep(time.Millisecond)
	}
}

// noUpdateSince fails the test if an update runs after at within a
// while.
func (h *host) noUpdateSince(at time.Time) {
	h.t.Helper()
	time.Sleep(50 * time.Millisecond)
	if st := h.status(); st.Last == nil || !st.Last.At.Equal(at) {
		h.t.Errorf("last update = %+v, want still the one at %v", st.Last, at)
	}
}

func TestTheUpdaterUpdatesOnceADay(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.run()
	first := h.clock.now()
	if r := h.lastAt(first); r.Outcome != ytdlp.Updated {
		t.Errorf("first update = %+v, want updated", r)
	}

	h.clock.advance(23 * time.Hour)
	h.noUpdateSince(first)

	h.pypi.release(ytdlp.Stable, "2026.12.8")
	next := h.clock.advance(time.Hour)
	if r := h.lastAt(next); r.Outcome != ytdlp.Updated || r.To != "2026.12.8" {
		t.Errorf("a day later = %+v, want updated to 2026.12.8", r)
	}
}

func TestTheUpdaterCountsTheDayFromTheLastUpdateBeforeARestart(t *testing.T) {
	h := newHost(t)
	h.update()
	at := h.clock.now()
	h.clock.advance(12 * time.Hour)
	h.updater = h.newUpdater()
	h.run()
	h.noUpdateSince(at)
}

func TestAnUpdateNotTestedIsTriedAgainAnHourLater(t *testing.T) {
	h := newHost(t)
	id := h.paired("Bob's")
	h.configure(ytdlp.Settings{Channel: ytdlp.Stable, Egress: id, PickedBy: h.owner})
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.run()
	first := h.clock.now()
	if r := h.lastAt(first); r.Outcome != ytdlp.NotTested {
		t.Fatalf("with the Egress offline: %+v, want not tested", r)
	}

	h.online(id)
	h.clock.advance(59 * time.Minute)
	h.noUpdateSince(first)
	// Without waiting a day.
	next := h.clock.advance(time.Minute)
	if r := h.lastAt(next); r.Outcome != ytdlp.Updated {
		t.Errorf("an hour later = %+v, want updated", r)
	}
}

func TestAFailedUpdateIsTriedAgainTheNextDay(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.pypi.down = true
	h.run()
	first := h.clock.now()
	if r := h.lastAt(first); r.Outcome != ytdlp.Failed {
		t.Fatalf("with PyPI down: %+v, want failed", r)
	}

	h.pypi.setDown(false)
	h.clock.advance(time.Hour)
	h.noUpdateSince(first)
	next := h.clock.advance(23 * time.Hour)
	if r := h.lastAt(next); r.Outcome != ytdlp.Updated {
		t.Errorf("a day later = %+v, want updated", r)
	}
}

// update runs an update and returns its result, as Status reports it
// afterwards.
func (h *host) update() ytdlp.Result {
	h.t.Helper()
	h.updater.Update(h.t.Context())
	st := h.status()
	if st.Last == nil {
		h.t.Fatal("no last update after an update")
	}
	return *st.Last
}

func (h *host) status() ytdlp.Status {
	h.t.Helper()
	st, err := h.updater.Status(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return st
}

// inUse is the version of the yt-dlp jobs run.
func (h *host) inUse() string {
	h.t.Helper()
	v, err := h.pypi.Version(h.t.Context(), h.updater.Bin())
	if err != nil {
		h.t.Fatal(err)
	}
	return v
}

func TestWhoeverAskedHearsAfterEachUpdateWhateverItsOutcome(t *testing.T) {
	h := newHost(t)
	var heard atomic.Int32
	h.updater.AfterUpdate(func(context.Context) { heard.Add(1) })
	h.update()
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.update()
	if n := heard.Load(); n != 2 {
		t.Errorf("heard of %d updates, want 2", n)
	}
}

func TestAnUpdateInstallsTheNewerStableReleaseAfterTestingIt(t *testing.T) {
	h := newHost(t)
	if got := h.status().Version; got != "2026.12.6" {
		t.Errorf("version before = %q, want the image's 2026.12.6", got)
	}
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.pypi.release(ytdlp.Nightly, "2026.12.8.1200")

	r := h.update()
	if r.Outcome != ytdlp.Updated || r.From != "2026.12.6" || r.To != "2026.12.7" || r.Channel != ytdlp.Stable || !r.At.Equal(h.clock.now()) {
		t.Errorf("result = %+v, want updated from 2026.12.6 to 2026.12.7 on stable, now", r)
	}
	if got := h.inUse(); got != "2026.12.7" {
		t.Errorf("in use = %q, want 2026.12.7", got)
	}
	if got := h.status().Version; got != "2026.12.7" {
		t.Errorf("version after = %q, want 2026.12.7", got)
	}
	if got := h.pypi.checks(); len(got) != 1 || got[0] != (check{"2026.12.7", ""}) {
		t.Errorf("checks = %+v, want 2026.12.7 checked direct on a Host with no Egress", got)
	}
}

func TestAnUpdateThatFailsTheCheckIsRolledBack(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.update()
	h.pypi.release(ytdlp.Stable, "2026.12.9")
	h.pypi.broken["2026.12.9"] = "ERROR: [youtube] jNQXAC9IVRw: Sign in to confirm you're not a bot"

	r := h.update()
	if r.Outcome != ytdlp.RolledBack || r.From != "2026.12.7" || r.To != "2026.12.9" {
		t.Errorf("result = %+v, want rolled back from 2026.12.9 to 2026.12.7", r)
	}
	if !strings.Contains(r.Message, "Sign in to confirm") {
		t.Errorf("message = %q, want it to say why the check failed", r.Message)
	}
	if got := h.inUse(); got != "2026.12.7" {
		t.Errorf("in use = %q, want the previous 2026.12.7", got)
	}
	if got := h.status().Version; got != "2026.12.7" {
		t.Errorf("version = %q, want the previous 2026.12.7", got)
	}
}

// yt-dlp's warnings when it can't solve YouTube's JS challenges, as
// yt-dlp 2026.12.6 logs them.
const (
	noJSRuntime     = "WARNING: [youtube] No supported JavaScript runtime could be found. Only deno is enabled by default; to use another runtime add  --js-runtimes RUNTIME[:PATH]  to your command/config. YouTube extraction without a JS runtime has been deprecated, and some formats may be missing. See  https://github.com/yt-dlp/yt-dlp/wiki/EJS  for details on installing one"
	solverSkipped   = "WARNING: [youtube] [jsc] Remote components challenge solver script (deno) and NPM package (deno) were skipped. These may be required to solve JS challenges. You can enable these downloads with  --remote-components ejs:github  (recommended) or  --remote-components ejs:npm , respectively. For more information and alternatives, refer to  https://github.com/yt-dlp/yt-dlp/wiki/EJS"
	signatureFailed = "WARNING: [youtube] jNQXAC9IVRw: Signature solving failed: Some formats may be missing. Ensure you have a supported JavaScript runtime and challenge solver script distribution installed. Review any warnings presented before this message. For more details, refer to  https://github.com/yt-dlp/yt-dlp/wiki/EJS"
	nFailed         = "WARNING: [youtube] jNQXAC9IVRw: n challenge solving failed: Some formats may be missing. Ensure you have a supported JavaScript runtime and challenge solver script distribution installed. Review any warnings presented before this message. For more details, refer to  https://github.com/yt-dlp/yt-dlp/wiki/EJS"
)

func TestAnUpdateThatCantSolveYouTubesChallengesIsRolledBack(t *testing.T) {
	for _, tc := range []struct {
		name     string
		warnings []string
		cause    string
	}{
		{"no JS runtime", []string{noJSRuntime}, "has no JS runtime"},
		{"no solver scripts", []string{solverSkipped, nFailed}, "has no challenge solver scripts"},
		{"signature", []string{signatureFailed}, "couldn't solve YouTube's signature challenge"},
		{"n", []string{nFailed}, "couldn't solve YouTube's n challenge"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHost(t)
			h.pypi.release(ytdlp.Stable, "2026.12.7")
			h.update()
			h.pypi.release(ytdlp.Stable, "2026.12.9")
			h.pypi.warns["2026.12.9"] = tc.warnings

			r := h.update()
			if r.Outcome != ytdlp.RolledBack || r.From != "2026.12.7" || r.To != "2026.12.9" {
				t.Errorf("result = %+v, want rolled back from 2026.12.9 to 2026.12.7", r)
			}
			if !strings.Contains(r.Message, tc.cause) {
				t.Errorf("message = %q, want it to say it %s", r.Message, tc.cause)
			}
			if got := h.inUse(); got != "2026.12.7" {
				t.Errorf("in use = %q, want the previous 2026.12.7", got)
			}
		})
	}
}

func TestOtherWarningsDontFailTheCheck(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.pypi.warns["2026.12.7"] = []string{"WARNING: [youtube] jNQXAC9IVRw: Some web client https formats have been skipped as they are missing a URL."}

	if r := h.update(); r.Outcome != ytdlp.Updated {
		t.Errorf("result = %+v, want updated", r)
	}
}

func TestAFirstUpdateThatFailsTheCheckKeepsTheImagesYtDlp(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.pypi.broken["2026.12.7"] = "ERROR: broken"

	if r := h.update(); r.Outcome != ytdlp.RolledBack {
		t.Errorf("outcome = %q, want rolled back", r.Outcome)
	}
	if got := h.updater.Bin(); got != "yt-dlp" {
		t.Errorf("bin = %q, want the image's yt-dlp", got)
	}
}

func TestOnlyTheVersionInUseAndTheOneBeforeAreKept(t *testing.T) {
	h := newHost(t)
	for _, v := range []string{"2026.12.7", "2026.12.8", "2026.12.9", "2026.12.10"} {
		h.pypi.release(ytdlp.Stable, v)
		h.update()
	}
	h.pypi.release(ytdlp.Stable, "2026.12.11")
	h.pypi.broken["2026.12.11"] = "ERROR: broken"
	h.update()

	entries, err := os.ReadDir(filepath.Join(h.dir, "venvs"))
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, e := range entries {
		v, err := h.pypi.Version(t.Context(), filepath.Join(h.dir, "venvs", e.Name(), "bin", "yt-dlp"))
		if err != nil {
			t.Fatal(err)
		}
		kept = append(kept, v)
	}
	slices.Sort(kept)
	if want := []string{"2026.12.10", "2026.12.9"}; !slices.Equal(kept, want) {
		t.Errorf("venvs kept = %v, want %v", kept, want)
	}
}

func TestAnUpdateWithNothingNewerChangesNothing(t *testing.T) {
	h := newHost(t)
	r := h.update()
	if r.Outcome != ytdlp.UpToDate || r.From != "2026.12.6" {
		t.Errorf("result = %+v, want up to date at 2026.12.6", r)
	}
	if got := h.pypi.checks(); len(got) != 0 {
		t.Errorf("checks = %+v, want none", got)
	}
	if got := h.updater.Bin(); got != "yt-dlp" {
		t.Errorf("bin = %q, want the image's yt-dlp", got)
	}
}

func TestAnUpdateReinstallsTheLatestYtDlpWhenTheOneInUseCantSolveChallenges(t *testing.T) {
	for _, tc := range []struct {
		name string
		// first is the version updated to before, "" to stay on the image's.
		first string
	}{
		{"the image's", ""},
		{"a self-updated one", "2026.12.12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHost(t)
			latest := "2026.12.6"
			if tc.first != "" {
				latest = tc.first
				h.pypi.release(ytdlp.Stable, latest)
				h.update()
			}
			h.withoutSolver(ytdlp.Solver{Runtimes: []string{"deno-2.7.4"}, Pinned: "0.9.0"})

			r := h.update()
			if r.Outcome != ytdlp.Updated || r.From != latest || r.To != latest {
				t.Errorf("result = %+v, want %s reinstalled", r, latest)
			}
			if want := "yt-dlp " + latest + " was reinstalled with its challenge solver"; !strings.Contains(r.Message, want) {
				t.Errorf("message = %q, want it to say %q", r.Message, want)
			}
			if got := h.pypi.checks(); len(got) == 0 || got[len(got)-1].version != latest {
				t.Errorf("checks = %+v, want the reinstalled %s checked", got, latest)
			}
			if got := h.updater.SolverLacks().String(); got != "" {
				t.Errorf("solver missing after the reinstall = %q, want nothing", got)
			}
		})
	}
}

func TestAReinstallThatFailsTheCheckIsRolledBack(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.12")
	h.update()
	h.withoutSolver(ytdlp.Solver{Pinned: "0.9.0"})
	inUse := program(h.updater.Bin())
	h.pypi.warns["2026.12.12"] = []string{noJSRuntime}

	r := h.update()
	if r.Outcome != ytdlp.RolledBack || !strings.Contains(r.Message, "has no JS runtime") {
		t.Errorf("result = %+v, want rolled back, saying why", r)
	}
	if got := program(h.updater.Bin()); got != inUse {
		t.Errorf("in use = %q, want still %q", got, inUse)
	}
}

func TestAnUpdateWithNothingNewerKeepsAYtDlpThatSolvesChallenges(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.12")
	h.update()
	inUse := program(h.updater.Bin())

	r := h.update()
	if r.Outcome != ytdlp.UpToDate || r.From != "2026.12.12" || r.To != "" {
		t.Errorf("result = %+v, want up to date at 2026.12.12", r)
	}
	if got := program(h.updater.Bin()); got != inUse {
		t.Errorf("in use = %q, want still %q", got, inUse)
	}
}

func TestAnUpdateWithNothingNewerKeepsAYtDlpThatDoesntSayWhatItSolvesWith(t *testing.T) {
	h := newHost(t)
	h.pypi.mu.Lock()
	h.pypi.unreadable["yt-dlp"] = true
	h.pypi.mu.Unlock()

	r := h.update()
	if r.Outcome != ytdlp.UpToDate || r.From != "2026.12.6" {
		t.Errorf("result = %+v, want up to date at 2026.12.6", r)
	}
	if got := h.pypi.checks(); len(got) != 0 {
		t.Errorf("checks = %+v, want none", got)
	}
}

func TestAReinstallThatStillCantSolveChallengesIsRolledBack(t *testing.T) {
	h := newHost(t)
	h.withoutSolver(ytdlp.Solver{Scripts: "0.9.0", Pinned: "0.9.0"})
	h.pypi.mu.Lock()
	h.pypi.installed = &ytdlp.Solver{Scripts: "0.9.0", Pinned: "0.9.0"}
	h.pypi.mu.Unlock()

	r := h.update()
	if r.Outcome != ytdlp.RolledBack || !strings.Contains(r.Message, "it has no JS runtime") {
		t.Errorf("result = %+v, want rolled back, saying it has no JS runtime", r)
	}
	if got := h.updater.Bin(); got != "yt-dlp" {
		t.Errorf("bin = %q, want still the image's yt-dlp", got)
	}
}

func TestAnUpdateThatCantSolveChallengesWithoutWarningIsRolledBack(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.pypi.mu.Lock()
	h.pypi.installed = &ytdlp.Solver{Runtimes: []string{"deno-2.7.4"}, Scripts: "0.8.0", Pinned: "0.9.0"}
	h.pypi.mu.Unlock()

	r := h.update()
	if r.Outcome != ytdlp.RolledBack || !strings.Contains(r.Message, "matching its version (yt-dlp-ejs 0.9.0)") {
		t.Errorf("result = %+v, want rolled back, saying which scripts it lacks", r)
	}
	if got := h.inUse(); got != "2026.12.6" {
		t.Errorf("in use = %q, want still 2026.12.6", got)
	}
}

func TestAnUpdateAsksEachYtDlpWhatItSolvesWithOnce(t *testing.T) {
	for _, tc := range []struct {
		name    string
		release string
		want    ytdlp.Outcome
	}{
		{"up to date", "2026.12.6", ytdlp.UpToDate},
		{"updated", "2026.12.7", ytdlp.Updated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHost(t)
			h.pypi.release(ytdlp.Stable, tc.release)
			before := h.pypi.solverChecks()
			if r := h.update(); r.Outcome != tc.want {
				t.Fatalf("result = %+v, want %s", r, tc.want)
			}
			if got := h.pypi.solverChecks() - before; got != 1 {
				t.Errorf("asked %d times what it solves with, want once", got)
			}
		})
	}
}

func TestTheUpdaterTellsWhatTheYtDlpInUseLacksToSolveChallenges(t *testing.T) {
	for _, tc := range []struct {
		name   string
		solver ytdlp.Solver
		want   string
	}{
		{"fine", fineSolver, ""},
		{"no runtime", ytdlp.Solver{Scripts: "0.9.0", Pinned: "0.9.0"}, "it has no JS runtime"},
		{"no scripts", ytdlp.Solver{Runtimes: []string{"deno-2.7.4"}, Pinned: "0.9.0"}, "it has no challenge solver scripts matching its version (yt-dlp-ejs 0.9.0)"},
		{"other scripts", ytdlp.Solver{Runtimes: []string{"deno-2.7.4"}, Scripts: "0.8.0", Pinned: "0.9.0"}, "it has no challenge solver scripts matching its version (yt-dlp-ejs 0.9.0)"},
		{"neither", ytdlp.Solver{Pinned: "0.9.0"}, "it has no JS runtime, and it has no challenge solver scripts matching its version (yt-dlp-ejs 0.9.0)"},
		{"no pin known", ytdlp.Solver{Runtimes: []string{"deno-2.7.4"}}, "it has no challenge solver scripts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHost(t)
			h.withoutSolver(tc.solver)
			if got := h.updater.SolverLacks().String(); got != "" {
				t.Errorf("before any check = %q, want nothing", got)
			}
			h.updater.CheckInUse(t.Context())
			if got := h.updater.SolverLacks().String(); got != tc.want {
				t.Errorf("solver missing = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEachUpdateChecksTheSolverOfTheYtDlpInUse(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.withoutSolver(ytdlp.Solver{Pinned: "0.9.0"})
	h.updater.CheckInUse(t.Context())
	if got := h.updater.SolverLacks().String(); got == "" {
		t.Fatal("solver missing = \"\", want the image's lacks")
	}
	if r := h.update(); r.Outcome != ytdlp.Updated {
		t.Fatalf("result = %+v, want updated", r)
	}
	if got := h.updater.SolverLacks().String(); got != "" {
		t.Errorf("after the update: solver missing = %q, want nothing", got)
	}
	h.withoutSolver(ytdlp.Solver{Scripts: "0.9.0", Pinned: "0.9.0"})
	h.pypi.setDown(true)
	h.update()
	if got := h.updater.SolverLacks().String(); got != "it has no JS runtime" {
		t.Errorf("after a failed update: solver missing = %q, want the runtime missing", got)
	}
}

// paired pairs an Egress for the Owner, not yet connected.
func (h *host) paired(name string) int64 {
	h.t.Helper()
	token, _, err := h.db.CreateEgressPairing(h.t.Context(), h.owner, name, time.Now())
	if err != nil {
		h.t.Fatal(err)
	}
	e, _, err := h.db.PairEgress(h.t.Context(), token, time.Now())
	if err != nil {
		h.t.Fatal(err)
	}
	return e.ID
}

// online connects Egress id to the Hub over an in-memory tunnel.
func (h *host) online(id int64) {
	h.t.Helper()
	hostEnd, homeEnd := net.Pipe()
	ctx, cancel := context.WithCancel(h.t.Context())
	up := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = h.hub.Serve(ctx, id, hostEnd, func() { close(up) })
	}()
	go func() { _ = agent.Serve(ctx, homeEnd, &agent.Dialer{Allow: agent.DefaultAllowlist()}) }()
	<-up
	h.t.Cleanup(func() {
		cancel()
		<-done
	})
}

func (h *host) configure(s ytdlp.Settings) {
	h.t.Helper()
	if err := h.updater.Configure(h.t.Context(), s); err != nil {
		h.t.Fatal(err)
	}
}

func TestTheCheckRunsThroughThePickedEgress(t *testing.T) {
	h := newHost(t)
	h.paired("Alice's")
	bobs := h.paired("Bob's")
	h.online(bobs)
	h.configure(ytdlp.Settings{Channel: ytdlp.Stable, Egress: bobs, PickedBy: h.owner})
	h.pypi.release(ytdlp.Stable, "2026.12.7")

	if r := h.update(); r.Outcome != ytdlp.Updated {
		t.Errorf("result = %+v, want updated", r)
	}
	if got := h.pypi.checks(); len(got) != 1 || got[0].proxy == "" {
		t.Errorf("checks = %+v, want one through a proxy", got)
	}
	uses, err := h.db.EgressUses(t.Context(), bobs)
	if err != nil || len(uses) != 1 || uses[0].Who != "alice (yt-dlp update)" || uses[0].User != h.owner {
		t.Errorf("usage log of the picked Egress = %+v, %v; want the yt-dlp update's check", uses, err)
	}
}

// pairedFor pairs an Egress for the User user, not yet connected.
func (h *host) pairedFor(user int64, name string) int64 {
	h.t.Helper()
	token, _, err := h.db.CreateEgressPairing(h.t.Context(), user, name, time.Now())
	if err != nil {
		h.t.Fatal(err)
	}
	e, _, err := h.db.PairEgress(h.t.Context(), token, time.Now())
	if err != nil {
		h.t.Fatal(err)
	}
	return e.ID
}

// An Owner sees every Egress but uses only those they paired or that are
// shared with them, for the check as for anything else.
func TestTheCheckRunsOnlyThroughAnEgressItsPickerMayUse(t *testing.T) {
	h := newHost(t)
	bob, err := h.db.CreateUser(t.Context(), "bob", "h", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	bobs := h.pairedFor(bob.ID, "Bob's")
	h.online(bobs)
	s := ytdlp.Settings{Channel: ytdlp.Stable, Egress: bobs, PickedBy: h.owner}
	if err := h.updater.Configure(t.Context(), s); !errors.Is(err, ytdlp.ErrEgressNotYours) {
		t.Errorf("pick bob's unshared Egress: err = %v, want ErrEgressNotYours", err)
	}
	if err := h.db.ShareEgress(t.Context(), store.EgressShare{Egress: bobs, User: h.owner}); err != nil {
		t.Fatal(err)
	}
	h.configure(s)
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	if err := h.db.UnshareEgress(t.Context(), bobs, h.owner); err != nil {
		t.Fatal(err)
	}

	r := h.update()
	if r.Outcome != ytdlp.NotTested || !strings.Contains(r.Message, "shared") {
		t.Errorf("after bob stopped sharing: %+v, want not tested, saying why", r)
	}
	if got := h.pypi.checks(); len(got) != 0 {
		t.Errorf("checks = %+v, want none", got)
	}
}

func TestAnUpdateIsSkippedAsNotTestedWhenThePickedEgressIsOffline(t *testing.T) {
	h := newHost(t)
	id := h.paired("Bob's")
	h.configure(ytdlp.Settings{Channel: ytdlp.Stable, Egress: id, PickedBy: h.owner})
	h.pypi.release(ytdlp.Stable, "2026.12.7")

	r := h.update()
	if r.Outcome != ytdlp.NotTested || r.From != "2026.12.6" || r.To != "" {
		t.Errorf("result = %+v, want not tested, still at 2026.12.6", r)
	}
	if got := h.inUse(); got != "2026.12.6" {
		t.Errorf("in use = %q, want 2026.12.6", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(h.dir, "venvs")); len(entries) != 0 {
		t.Errorf("venvs = %d, want none: the update is skipped", len(entries))
	}
}

func TestAnUpdateIsSkippedAsNotTestedWhenThePickedEgressIsPaused(t *testing.T) {
	h := newHost(t)
	id := h.paired("Bob's")
	h.online(id)
	h.configure(ytdlp.Settings{Channel: ytdlp.Stable, Egress: id, PickedBy: h.owner})
	if err := h.db.SetEgressPaused(t.Context(), id, true); err != nil {
		t.Fatal(err)
	}
	h.pypi.release(ytdlp.Stable, "2026.12.7")

	if r := h.update(); r.Outcome != ytdlp.NotTested {
		t.Errorf("result = %+v, want not tested", r)
	}
}

func TestAnUpdateIsNotTestedWhenEgressesArePairedButNoneIsPicked(t *testing.T) {
	h := newHost(t)
	h.online(h.paired("Bob's"))
	h.pypi.release(ytdlp.Stable, "2026.12.7")

	r := h.update()
	if r.Outcome != ytdlp.NotTested || !strings.Contains(r.Message, "Host settings") {
		t.Errorf("result = %+v, want not tested, pointing to Host settings", r)
	}
	if got := h.pypi.checks(); len(got) != 0 {
		t.Errorf("checks = %+v, want none: never direct on a Host with Egresses", got)
	}
}

// egressesOn turns the Egress Feature switch on or off.
func (h *host) egressesOn(on bool) {
	h.t.Helper()
	if err := h.switches.Set(h.t.Context(), feature.Egress, on); err != nil {
		h.t.Fatal(err)
	}
}

func TestWithEgressesOffTheCheckRunsDirectAndThePickedEgressIsKept(t *testing.T) {
	h := newHost(t)
	alices := h.paired("Alice's")
	h.online(alices)
	picked := ytdlp.Settings{Channel: ytdlp.Stable, Egress: alices, PickedBy: h.owner}
	h.configure(picked)
	h.egressesOn(false)
	h.pypi.release(ytdlp.Stable, "2026.12.7")

	if r := h.update(); r.Outcome != ytdlp.Updated {
		t.Errorf("off, picked Egress: result = %+v, want updated", r)
	}
	if got := h.pypi.checks(); len(got) != 1 || got[0].proxy != "" {
		t.Errorf("checks = %+v, want one, direct", got)
	}
	if uses, err := h.db.EgressUses(t.Context(), alices); err != nil || len(uses) != 0 {
		t.Errorf("usage log of the picked Egress = %+v, %v; want none", uses, err)
	}

	// The web UI shows no Egress choice while off, so it sends none.
	h.configure(ytdlp.Settings{Channel: ytdlp.Nightly, PickedBy: h.owner})
	h.egressesOn(true)
	if got := h.status().Settings; got != (ytdlp.Settings{Channel: ytdlp.Nightly, Egress: alices, PickedBy: h.owner}) {
		t.Errorf("on again: settings = %+v, want nightly through the Egress picked before", got)
	}
}

func TestWithEgressesOffTheCheckRunsDirectThoughNoneIsPicked(t *testing.T) {
	h := newHost(t)
	h.online(h.paired("Bob's"))
	h.egressesOn(false)
	h.pypi.release(ytdlp.Stable, "2026.12.7")

	if r := h.update(); r.Outcome != ytdlp.Updated {
		t.Errorf("result = %+v, want updated", r)
	}
	if got := h.pypi.checks(); len(got) != 1 || got[0].proxy != "" {
		t.Errorf("checks = %+v, want one, direct", got)
	}
}

func TestNightlyIsOptIn(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.pypi.release(ytdlp.Nightly, "2026.12.8.1200")
	if got := h.status().Settings.Channel; got != ytdlp.Stable {
		t.Errorf("default channel = %q, want stable", got)
	}

	h.configure(ytdlp.Settings{Channel: ytdlp.Nightly})
	if r := h.update(); r.Outcome != ytdlp.Updated || r.To != "2026.12.8.1200" || r.Channel != ytdlp.Nightly {
		t.Errorf("result = %+v, want updated to the nightly 2026.12.8.1200", r)
	}
	h.configure(ytdlp.Settings{Channel: ytdlp.Stable})
	if r := h.update(); r.Outcome != ytdlp.Updated || r.To != "2026.12.7" {
		t.Errorf("back on stable: result = %+v, want updated to the stable 2026.12.7", r)
	}
}

func TestSettingsNeedAKnownChannelAndEgress(t *testing.T) {
	h := newHost(t)
	if err := h.updater.Configure(t.Context(), ytdlp.Settings{Channel: "beta"}); !errors.Is(err, ytdlp.ErrUnknownChannel) {
		t.Errorf("channel beta: err = %v, want ErrUnknownChannel", err)
	}
	if err := h.updater.Configure(t.Context(), ytdlp.Settings{Channel: ytdlp.Stable, Egress: 42}); !errors.Is(err, ytdlp.ErrUnknownEgress) {
		t.Errorf("Egress 42: err = %v, want ErrUnknownEgress", err)
	}
	if got := h.status().Settings; got != (ytdlp.Settings{Channel: ytdlp.Stable}) {
		t.Errorf("settings = %+v, want the defaults kept", got)
	}
}

func TestAnUpdateThatCantInstallFailsAndKeepsTheVersionInUse(t *testing.T) {
	h := newHost(t)
	h.pypi.release(ytdlp.Stable, "2026.12.7")
	h.pypi.down = true

	r := h.update()
	if r.Outcome != ytdlp.Failed || !strings.Contains(r.Message, "could not reach PyPI") {
		t.Errorf("result = %+v, want failed saying pip couldn't reach PyPI", r)
	}
	if got := h.inUse(); got != "2026.12.6" {
		t.Errorf("in use = %q, want 2026.12.6", got)
	}
}
