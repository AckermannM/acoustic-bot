// Package ytdlp keeps yt-dlp current without rebuilding the image (PRD
// 3.5): once a day an Updater installs the latest release of the Owner's
// channel into a new venv on the data volume, checks it with a short
// extraction through the Egress an Owner picked, and only then makes it
// the yt-dlp every job runs. One that fails the check is thrown away, so
// the previous version stays in use.
//
// Until the first update the image's pinned yt-dlp is the one in use.
package ytdlp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// Why Configure refuses settings.
var (
	ErrUnknownChannel = errors.New(`the channel must be "stable" or "nightly"`)
	ErrUnknownEgress  = errors.New("there is no such Egress")
	ErrEgressNotYours = errors.New("you may pick only an Egress you paired or that is shared with you")
)

// Purpose names the check in the picked Egress's usage log.
const Purpose = "yt-dlp update"

// Channel is the release channel updates come from.
type Channel string

// The Channels: yt-dlp's stable releases, and its nightly builds, which an
// Owner opts into.
const (
	Stable  Channel = "stable"
	Nightly Channel = "nightly"
)

// Settings are what an Owner sets in Host settings.
type Settings struct {
	Channel Channel `json:"channel"`
	// Egress is the Egress the check runs through, 0 if none is picked.
	Egress int64 `json:"egress"`
	// PickedBy is the Owner who picked it: the check uses the Egress as
	// theirs, so only while they paired it or it is shared with them.
	PickedBy int64 `json:"pickedBy,omitempty"`
}

// Outcome is how an update ended. Its value is a stable name used in the
// API and the database.
type Outcome string

// The Outcomes.
const (
	// Updated: a newer yt-dlp passed the check and is now in use.
	Updated Outcome = "updated"
	// UpToDate: the channel had nothing newer than the yt-dlp in use.
	UpToDate Outcome = "up_to_date"
	// RolledBack: the new yt-dlp failed the check, so the previous one
	// stays in use.
	RolledBack Outcome = "rolled_back"
	// NotTested: the check couldn't run, as the picked Egress is offline,
	// so the update was skipped.
	NotTested Outcome = "not_tested"
	// Failed: the update itself failed, such as pip not reaching PyPI.
	Failed Outcome = "failed"
)

// Result is what one update did.
type Result struct {
	At      time.Time `json:"at"`
	Channel Channel   `json:"channel"`
	Outcome Outcome   `json:"outcome"`
	// From is the version in use before; To the version installed, which
	// is in use now only if the Outcome is Updated.
	From string `json:"from"`
	To   string `json:"to,omitempty"`
	// Message says what happened, fit to show an Owner.
	Message string `json:"message"`
}

// Status is what Owners see.
type Status struct {
	// Version is the yt-dlp in use.
	Version  string
	Settings Settings
	// Last is the last update's result, nil before the first.
	Last *Result
}

// Env is what touches Python, pip and yt-dlp; Python in production.
type Env interface {
	// Install creates a venv at venv and installs the latest yt-dlp of
	// ch into it, as venv/bin/yt-dlp, with the challenge solver scripts
	// that yt-dlp pins.
	Install(ctx context.Context, venv string, ch Channel) error
	// Version returns the version of the yt-dlp program bin.
	Version(ctx context.Context, bin string) (string, error)
	// Extract runs a short extraction with bin through proxy ("" for
	// direct) and says what it found and what yt-dlp warned about.
	Extract(ctx context.Context, bin, proxy string) (Extraction, error)
	// Solver says what the yt-dlp program bin has to solve YouTube's JS
	// challenges with, without going online.
	Solver(ctx context.Context, bin string) (Solver, error)
}

// Solver is what a yt-dlp has to solve YouTube's JS challenges (signature
// and n) with: a JS runtime, and the challenge solver scripts (yt-dlp-ejs)
// of the version it pins.
type Solver struct {
	// Runtimes are the JS runtimes it found, such as "deno-2.7.4".
	Runtimes []string
	// Scripts is the version of the solver scripts it found, "" if none.
	Scripts string
	// Pinned is the version of the scripts it pins, "" if unknown.
	Pinned string
}

// Lacks says what keeps it from solving the challenges.
func (s Solver) Lacks() Lacks {
	var l Lacks
	if len(s.Runtimes) == 0 {
		l = append(l, lacksRuntime)
	}
	switch {
	case s.Pinned != "" && s.Scripts != s.Pinned:
		l = append(l, lacksScripts+" matching its version (yt-dlp-ejs "+s.Pinned+")")
	case s.Scripts == "":
		l = append(l, lacksScripts)
	}
	return l
}

// Lacks are what keep a yt-dlp from solving YouTube's JS challenges, each
// a clause such as "it has no JS runtime"; none if nothing does. Without
// a solution some formats are refused with HTTP 403.
type Lacks []string

// What keeps a yt-dlp from solving YouTube's JS challenges.
const (
	lacksRuntime = "it has no JS runtime"
	lacksScripts = "it has no challenge solver scripts"
)

// String joins them into one clause.
func (l Lacks) String() string { return strings.Join(l, ", and ") }

// Extraction is what a short extraction found.
type Extraction struct {
	// Title is the video's title.
	Title string
	// Warnings are the warnings yt-dlp logged, one per line, as it
	// printed them ("WARNING: ...").
	Warnings []string
}

// challengeWarnings are the parts of yt-dlp's warnings that say it can't
// solve YouTube's JS challenges, and what each means.
var challengeWarnings = []struct{ part, lack string }{
	{"No supported JavaScript runtime could be found", lacksRuntime},
	{"challenge solver script", lacksScripts},
	{"Signature solving failed", "it couldn't solve YouTube's signature challenge"},
	{"n challenge solving failed", "it couldn't solve YouTube's n challenge"},
}

// Lacks says what kept yt-dlp from solving YouTube's challenges, as its
// warnings tell.
func (x Extraction) Lacks() Lacks {
	var l Lacks
	for _, w := range challengeWarnings {
		if slices.ContainsFunc(x.Warnings, func(s string) bool { return strings.Contains(s, w.part) }) {
			l = append(l, w.lack)
		}
	}
	return l
}

// Store is what an Updater needs from the database; *store.Store is one.
type Store interface {
	Setting(ctx context.Context, key store.SettingKey, v any) (bool, error)
	SetSetting(ctx context.Context, key store.SettingKey, v any) error
	AnyEgress(ctx context.Context) (bool, error)
	Egress(ctx context.Context, id int64) (store.Egress, error)
	UsableEgresses(ctx context.Context, userID int64, since time.Time) ([]store.EgressAccess, error)
}

// Options configures an Updater.
type Options struct {
	// Dir is the writable directory the venvs go in, on the data volume.
	Dir    string
	Env    Env
	Store  Store
	Router egress.Routes
	// Features tells whether the Egress Feature switch is on. While it is
	// off the check runs direct and the picked Egress is kept for when it
	// is back on.
	Features feature.Check
	// Image is the program name of the image's yt-dlp, found on the
	// PATH; "yt-dlp" if empty.
	Image string
	// Now returns the time; time.Now if nil.
	Now func() time.Time
	// Log reports updates; slog.Default() if nil.
	Log *slog.Logger
	// FirstCheck is how long Run waits after starting before it looks
	// whether an update is due, so the picked Egress can reconnect after
	// a restart; DefaultFirstCheck if 0.
	FirstCheck time.Duration
	// Every is how often Run looks again; DefaultEvery if 0.
	Every time.Duration
}

// Defaults for Options, and how often yt-dlp is updated.
const (
	DefaultFirstCheck = 5 * time.Minute
	DefaultEvery      = time.Hour
	// Interval is the time between updates, a failed one included.
	Interval = 24 * time.Hour
	// RetryNotTested is when an update that couldn't be tested, as the
	// picked Egress was offline, is tried again.
	RetryNotTested = time.Hour
	// updateTimeout bounds one update: making the venv, pip and the check.
	updateTimeout = 10 * time.Minute
	// solverTimeout bounds a look at the yt-dlp in use: whether it runs
	// and what it solves YouTube's challenges with.
	solverTimeout = time.Minute
)

// Updater updates yt-dlp.
type Updater struct {
	o Options
	// mu serialises updates.
	mu sync.Mutex
	// listenersMu guards listeners.
	listenersMu sync.Mutex
	// listeners run after each update.
	listeners []func(ctx context.Context)
	// inUseMu guards inUse.
	inUseMu sync.Mutex
	// inUse is what the yt-dlp in use was found to be when last looked
	// at.
	inUse seen
}

// seen is what a look at a yt-dlp found.
type seen struct {
	// runs tells whether it ran.
	runs bool
	// lacks is what it lacks to solve YouTube's JS challenges.
	lacks Lacks
}

// CheckInUse looks whether the yt-dlp in use runs and what it lacks to
// solve YouTube's JS challenges, for Runs and SolverLacks to tell. Each
// update looks too; call it when the Host starts.
func (u *Updater) CheckInUse(ctx context.Context) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.checkInUse(ctx)
}

// Runs tells whether the yt-dlp in use ran when last looked at, false
// before CheckInUse. It doesn't run yt-dlp.
func (u *Updater) Runs() bool {
	u.inUseMu.Lock()
	defer u.inUseMu.Unlock()
	return u.inUse.runs
}

// SolverLacks says what the yt-dlp in use lacked to solve YouTube's JS
// challenges when last looked at, nothing before CheckInUse. It doesn't
// run yt-dlp.
func (u *Updater) SolverLacks() Lacks {
	u.inUseMu.Lock()
	defer u.inUseMu.Unlock()
	return u.inUse.lacks
}

// checkInUse is CheckInUse with u.mu held.
func (u *Updater) checkInUse(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, solverTimeout)
	defer cancel()
	f := seen{}
	bin := u.Bin()
	if _, err := u.o.Env.Version(ctx, bin); err != nil {
		u.o.Log.WarnContext(ctx, "yt-dlp version", "bin", bin, "err", err)
	} else {
		f = seen{runs: true, lacks: u.solverLacks(ctx, bin)}
	}
	u.remember(f)
}

// remember keeps f as what the yt-dlp in use was found to be.
func (u *Updater) remember(f seen) {
	u.inUseMu.Lock()
	defer u.inUseMu.Unlock()
	u.inUse = f
}

// solverLacks says what the yt-dlp program bin lacks to solve YouTube's
// challenges. One that doesn't tell what it has is logged and counts as
// lacking nothing: whether it runs is another matter.
func (u *Updater) solverLacks(ctx context.Context, bin string) Lacks {
	s, err := u.o.Env.Solver(ctx, bin)
	if err != nil {
		u.o.Log.WarnContext(ctx, "look at yt-dlp's challenge solver", "bin", bin, "err", err)
		return nil
	}
	return s.Lacks()
}

// AfterUpdate has f run after each update, whatever its outcome, as the
// yt-dlp in use may have changed.
func (u *Updater) AfterUpdate(f func(ctx context.Context)) {
	u.listenersMu.Lock()
	defer u.listenersMu.Unlock()
	u.listeners = append(u.listeners, f)
}

// NewUpdater returns an Updater as o says.
func NewUpdater(o Options) *Updater {
	// It goes on the PATH, so it must not depend on the working directory.
	if abs, err := filepath.Abs(o.Dir); err == nil {
		o.Dir = abs
	}
	if o.Image == "" {
		o.Image = "yt-dlp"
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.FirstCheck == 0 {
		o.FirstCheck = DefaultFirstCheck
	}
	if o.Every == 0 {
		o.Every = DefaultEvery
	}
	return &Updater{o: o}
}

// Run updates yt-dlp whenever an update is due, until ctx ends.
func (u *Updater) Run(ctx context.Context) {
	t := time.NewTimer(u.o.FirstCheck)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		due, err := u.due(ctx)
		if err != nil && ctx.Err() == nil {
			u.o.Log.ErrorContext(ctx, "read the last yt-dlp update", "err", err)
		}
		if due {
			u.Update(ctx)
		}
		t.Reset(u.o.Every)
	}
}

// due reports whether an update is due: none ran yet, or the last is an
// Interval ago, or RetryNotTested if it wasn't tested.
func (u *Updater) due(ctx context.Context) (bool, error) {
	var last Result
	ok, err := u.o.Store.Setting(ctx, store.SettingYtDlpLast, &last)
	if err != nil || !ok {
		return err == nil, err
	}
	wait := Interval
	if last.Outcome == NotTested {
		wait = RetryNotTested
	}
	return u.o.Now().Sub(last.At) >= wait, nil
}

// BinDir is the directory with the yt-dlp in use once an update put one
// there. Put it first on the PATH, so jobs that run "yt-dlp" run it; until
// it exists they run the image's.
func (u *Updater) BinDir() string {
	return filepath.Join(u.current(), "bin")
}

// Bin returns the yt-dlp program in use.
func (u *Updater) Bin() string {
	bin := filepath.Join(u.BinDir(), "yt-dlp")
	if _, err := os.Stat(bin); err == nil {
		return bin
	}
	return u.o.Image
}

func (u *Updater) current() string { return filepath.Join(u.o.Dir, "current") }
func (u *Updater) venvs() string   { return filepath.Join(u.o.Dir, "venvs") }

// Status returns the yt-dlp in use, the settings and the last update.
func (u *Updater) Status(ctx context.Context) (Status, error) {
	s, err := u.settings(ctx)
	if err != nil {
		return Status{}, err
	}
	st := Status{Settings: s}
	var last Result
	ok, err := u.o.Store.Setting(ctx, store.SettingYtDlpLast, &last)
	if err != nil {
		return Status{}, err
	}
	if ok {
		st.Last = &last
	}
	// A yt-dlp that doesn't run has no version to show; the settings and
	// the last update are still worth seeing.
	if st.Version, err = u.o.Env.Version(ctx, u.Bin()); err != nil {
		u.o.Log.WarnContext(ctx, "yt-dlp version", "bin", u.Bin(), "err", err)
	}
	return st, nil
}

func (u *Updater) settings(ctx context.Context) (Settings, error) {
	s := Settings{Channel: Stable}
	if _, err := u.o.Store.Setting(ctx, store.SettingYtDlp, &s); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// Configure saves an Owner's settings; the next update uses them. The
// Egress must be one s.PickedBy paired or that is shared with them. While
// the Egress Feature switch is off only the channel changes: the Egress
// picked before is kept.
func (u *Updater) Configure(ctx context.Context, s Settings) error {
	if s.Channel != Stable && s.Channel != Nightly {
		return ErrUnknownChannel
	}
	on, err := u.o.Features.On(ctx, feature.Egress)
	if err != nil {
		return err
	}
	if !on {
		saved, err := u.settings(ctx)
		if err != nil {
			return err
		}
		saved.Channel = s.Channel
		return u.o.Store.SetSetting(ctx, store.SettingYtDlp, saved)
	}
	if s.Egress == 0 {
		s.PickedBy = 0
		return u.o.Store.SetSetting(ctx, store.SettingYtDlp, s)
	}
	if _, err := u.o.Store.Egress(ctx, s.Egress); errors.Is(err, store.ErrNotFound) {
		return ErrUnknownEgress
	} else if err != nil {
		return err
	}
	usable, err := u.o.Store.UsableEgresses(ctx, s.PickedBy, u.o.Now())
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(usable, func(a store.EgressAccess) bool { return a.ID == s.Egress }) {
		return ErrEgressNotYours
	}
	return u.o.Store.SetSetting(ctx, store.SettingYtDlp, s)
}

// Update installs the latest yt-dlp of the Owner's channel, checks it and
// makes it the one in use if it passes, and records the result.
func (u *Updater) Update(ctx context.Context) Result {
	u.mu.Lock()
	defer u.mu.Unlock()
	updateCtx, cancel := context.WithTimeout(ctx, updateTimeout)
	r, inUse := u.update(updateCtx)
	cancel()
	// Unless the update looked at the yt-dlp now in use, look now.
	if inUse != nil {
		u.remember(*inUse)
	} else {
		u.checkInUse(ctx)
	}
	u.o.Log.InfoContext(ctx, "yt-dlp update", "outcome", r.Outcome, "from", r.From, "to", r.To, "message", r.Message)
	if err := u.o.Store.SetSetting(ctx, store.SettingYtDlpLast, r); err != nil {
		u.o.Log.ErrorContext(ctx, "record the yt-dlp update", "err", err)
	}
	u.listenersMu.Lock()
	listeners := slices.Clone(u.listeners)
	u.listenersMu.Unlock()
	for _, f := range listeners {
		f(ctx)
	}
	return r
}

// update returns the update's result and, if it looked at the yt-dlp in
// use once done, what it found.
func (u *Updater) update(ctx context.Context) (Result, *seen) {
	r := Result{At: u.o.Now(), Channel: Stable}
	var inUse *seen
	end := func(o Outcome, msg string) (Result, *seen) {
		r.Outcome, r.Message = o, msg
		return r, inUse
	}
	s, err := u.settings(ctx)
	if err != nil {
		return end(Failed, "Couldn't read the settings: "+err.Error())
	}
	r.Channel = s.Channel
	if r.From, err = u.o.Env.Version(ctx, u.Bin()); err != nil {
		return end(Failed, "Couldn't run the yt-dlp in use: "+err.Error())
	}
	// The way out is settled first: without one the update is skipped.
	// With Egresses off, it is direct.
	egresses, err := u.o.Features.On(ctx, feature.Egress)
	if err != nil {
		return end(Failed, "Couldn't read the Egress Feature switch: "+err.Error())
	}
	proxy := ""
	if egresses && s.Egress != 0 {
		route, err := u.o.Router.Route(ctx, egress.Job{User: s.PickedBy, Egress: s.Egress, Purpose: Purpose, URL: egress.CheckURL})
		switch {
		case errors.Is(err, egress.ErrOffline):
			return end(NotTested, "The Egress picked for the check is offline, so the update was skipped.")
		case errors.Is(err, egress.ErrPaused):
			return end(NotTested, "The Egress picked for the check is paused, so the update was skipped.")
		case errors.Is(err, egress.ErrQuotaUsed):
			return end(NotTested, "The daily quota on the Egress picked for the check is used up, so the update was skipped.")
		case errors.Is(err, egress.ErrNoEgress), errors.Is(err, egress.ErrNotAUser):
			return end(NotTested, "The Egress picked for the check no longer exists or is no longer shared with whoever picked it; pick another in Host settings.")
		case err != nil:
			return end(Failed, "Couldn't reach the Egress picked for the check: "+err.Error())
		}
		defer route.Done(context.WithoutCancel(ctx))
		proxy = route.Proxy()
	} else if egresses {
		if paired, err := u.o.Store.AnyEgress(ctx); err != nil {
			return end(Failed, "Couldn't look for Egresses: "+err.Error())
		} else if paired {
			return end(NotTested, "No Egress is picked for the check in Host settings, so the update was skipped.")
		}
	}

	if err := os.MkdirAll(u.venvs(), 0o755); err != nil {
		return end(Failed, err.Error())
	}
	venv, err := os.MkdirTemp(u.venvs(), "venv-")
	if err != nil {
		return end(Failed, err.Error())
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(venv)
		}
	}()
	if err := u.o.Env.Install(ctx, venv, s.Channel); err != nil {
		return end(Failed, "Couldn't install yt-dlp: "+err.Error())
	}
	bin := filepath.Join(venv, "bin", "yt-dlp")
	if r.To, err = u.o.Env.Version(ctx, bin); err != nil {
		return end(Failed, "Couldn't run the new yt-dlp: "+err.Error())
	}
	// The same version is reinstalled if the one in use can't solve
	// YouTube's challenges, such as one that updated itself before
	// updates installed the solver.
	var lacked Lacks
	if r.To == r.From {
		lacked = u.solverLacks(ctx, u.Bin())
		inUse = &seen{runs: true, lacks: lacked}
		if len(lacked) == 0 {
			r.To = ""
			return end(UpToDate, fmt.Sprintf("yt-dlp %s is the latest on %s.", r.From, s.Channel))
		}
	}
	x, err := u.o.Env.Extract(ctx, bin, proxy)
	if err != nil {
		return end(RolledBack, fmt.Sprintf("yt-dlp %s failed the check (%v), so %s stays in use.", r.To, err, r.From))
	}
	// Its warnings tell what it lacked for the video; its -v, what it
	// lacks for any, which a video that needed no solving doesn't show.
	lacks := x.Lacks()
	if len(lacks) == 0 {
		lacks = u.solverLacks(ctx, bin)
	}
	if len(lacks) > 0 {
		return end(RolledBack, fmt.Sprintf("yt-dlp %s failed the check (%s), so %s stays in use.", r.To, lacks, r.From))
	}
	if err := u.use(venv); err != nil {
		return end(Failed, "Couldn't switch to the new yt-dlp: "+err.Error())
	}
	keep = true
	inUse = &seen{runs: true}
	if len(lacked) > 0 {
		return end(Updated, fmt.Sprintf("yt-dlp %s was reinstalled with its challenge solver, which the one in use lacked (%s), and passed the check (it extracted %q).", r.To, lacked, x.Title))
	}
	return end(Updated, fmt.Sprintf("yt-dlp %s passed the check (it extracted %q) and is now in use.", r.To, x.Title))
}

// use makes the yt-dlp in venv the one in use, and removes all but it and
// the one it replaces, which jobs that started before may still run.
func (u *Updater) use(venv string) error {
	prev, _ := os.Readlink(u.current())
	tmp := u.current() + ".new"
	_ = os.Remove(tmp)
	if err := os.Symlink(filepath.Join("venvs", filepath.Base(venv)), tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, u.current()); err != nil {
		return err
	}
	entries, err := os.ReadDir(u.venvs())
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.Name() != filepath.Base(venv) && e.Name() != filepath.Base(prev) {
			_ = os.RemoveAll(filepath.Join(u.venvs(), e.Name()))
		}
	}
	return nil
}
