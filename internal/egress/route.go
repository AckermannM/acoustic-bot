package egress

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// Why a Router refuses a job. Their texts are fit to show the requester.
var (
	// ErrNotAUser refuses a job no User asked for: Guests and unlinked
	// Voice identities can't start yt-dlp jobs.
	ErrNotAUser = errors.New("only Users can do that: link your Voice identity to your User first")
	// ErrNoEgress refuses a User who has no Egress and none shared with
	// them, on a Host with Egresses.
	ErrNoEgress = errors.New("no egress available to you")
	// ErrQuotaUsed refuses a User whose daily quota is used up on every
	// Egress shared with them, and who has none of their own.
	ErrQuotaUsed = errors.New("your daily quota on the egresses shared with you is used up")
	// ErrNoneConnected fails a job when none of the Egresses its User may
	// use came online in time.
	ErrNoneConnected = errors.New("none of the egresses available to you is connected")
	// ErrPaused fails a job at once when every Egress its User may use
	// is paused: only a person resuming one helps, so it doesn't wait.
	ErrPaused = errors.New("your egress is paused; resume it in the web UI, or ask whoever shared it with you to")
)

// Defaults for RouterOptions.
const (
	DefaultWait = 10 * time.Minute
	defaultPoll = 5 * time.Second
	// quotaWindow is the "day" of a share's quota: a rolling one.
	quotaWindow = 24 * time.Hour
)

// Store is what a Router needs from the database; *store.Store is one.
type Store interface {
	AnyEgress(ctx context.Context) (bool, error)
	Egress(ctx context.Context, id int64) (store.Egress, error)
	UsableEgresses(ctx context.Context, userID int64, since time.Time) ([]store.EgressAccess, error)
	StartEgressUse(ctx context.Context, u store.EgressUse) (int64, error)
	FinishEgressUse(ctx context.Context, id, bytes int64) error
}

// RouterOptions configures a Router.
type RouterOptions struct {
	Store Store
	Hub   *Hub
	// Features tells whether the Egress Feature switch is on. While it is
	// off, every job goes direct, as on a Host with no Egress.
	Features feature.Check
	// Wait is how long a job waits for one of its User's Egresses to come
	// online before it fails; DefaultWait if 0.
	Wait time.Duration
	// Log reports what can't be recorded; slog.Default() if nil.
	Log *slog.Logger
	// Poll is how often a waiting job looks again, besides whenever an
	// Egress connects (to notice one resumed or newly shared).
	Poll time.Duration
}

// Router picks the Egress each yt-dlp job leaves through (PRD 3.2): one of
// its User's own that is connected, else a connected one shared with
// them. It never sends a job direct on a Host that has an Egress, unless
// the Egress Feature switch is off, nor through an Egress its User may
// not use.
type Router struct {
	o RouterOptions
}

// NewRouter returns a Router that picks among the Egresses in o.Store and
// leases them from o.Hub.
func NewRouter(o RouterOptions) *Router {
	if o.Wait == 0 {
		o.Wait = DefaultWait
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Poll == 0 {
		o.Poll = defaultPoll
	}
	return &Router{o: o}
}

// Job is one yt-dlp job that needs a way out.
type Job struct {
	// User is the User who asked for it, or 0 if none did; a Guest or an
	// unlinked Voice identity is none.
	User int64
	// Origin, for a job no User asked for (such as a re-download), is the
	// User who originally asked for the item: the job uses their
	// Egresses.
	Origin int64
	// Egress, if set, is the one Egress the job uses, such as the Test
	// button's or the yt-dlp update's check: it must be its User's own or
	// shared with them, as for any job. Such a job doesn't wait: it fails
	// with ErrOffline if the Egress isn't connected, ErrPaused if it is
	// paused.
	Egress int64
	// Purpose, if set, says in the usage log what the job was for, after
	// the User's name.
	Purpose string
	// URL is what yt-dlp fetches, for the usage log.
	URL string
	// Wait overrides RouterOptions.Wait if not 0.
	Wait time.Duration
}

// Routes picks the Exit each yt-dlp job takes. A Router is one, through
// Routes; it is the seam the packages that run yt-dlp jobs take, so tests
// can stand in for it.
type Routes interface {
	Route(ctx context.Context, job Job) (Exit, error)
}

// Exit is how one job's traffic leaves the Host; a *Route is one.
type Exit interface {
	// Proxy is the proxy to give yt-dlp, "" for direct.
	Proxy() string
	// Done ends the job's use of its Egress.
	Done(ctx context.Context)
}

// Routes returns rt as Routes.
func (rt *Router) Routes() Routes { return routes{rt} }

type routes struct{ rt *Router }

func (r routes) Route(ctx context.Context, job Job) (Exit, error) {
	route, err := r.rt.Route(ctx, job)
	if err != nil {
		return nil, err
	}
	return route, nil
}

// Route is how one job's traffic leaves the Host: through an Egress, or
// direct. Call Done when the job ends.
type Route struct {
	lease *Lease
	use   int64
	store Store
	log   *slog.Logger
	once  sync.Once
}

// Proxy returns the proxy URL to give yt-dlp (--proxy), or "" for a job
// that goes direct.
func (r *Route) Proxy() string {
	if r.lease == nil {
		return ""
	}
	return r.lease.URL()
}

// Egress returns the ID of the Egress the job leaves through, or 0 if it
// goes direct.
func (r *Route) Egress() int64 {
	if r.lease == nil {
		return 0
	}
	return r.lease.Egress()
}

// Bytes returns what the job's connections through its Egress have
// carried so far, both ways; 0 for a job that goes direct.
func (r *Route) Bytes() int64 {
	if r.lease == nil {
		return 0
	}
	return r.lease.Bytes()
}

// Done ends the job's use of its Egress and records in the usage log what
// it carried; a failure to record that is only logged. Calling it again
// does nothing.
func (r *Route) Done(ctx context.Context) {
	r.once.Do(func() {
		if r.lease == nil {
			return
		}
		r.lease.Release()
		if err := r.store.FinishEgressUse(ctx, r.use, r.lease.Bytes()); err != nil {
			r.log.ErrorContext(ctx, "record Egress use", "egress", r.lease.Egress(), "err", err)
		}
	})
}

// Route picks how job's traffic leaves the Host, waiting for an Egress to
// come online if need be, until ctx ends or the wait is over. Before it
// waits, it tells ctx's listener (package progress) which Egress it waits
// for. It is the one way into an Egress for a yt-dlp job.
func (rt *Router) Route(ctx context.Context, job Job) (*Route, error) {
	paired, err := rt.inUse(ctx)
	if err != nil {
		return nil, err
	}
	if !paired && job.Egress != 0 {
		return &Route{}, nil
	}
	user := job.User
	if user == 0 {
		user = job.Origin
	}
	if user == 0 {
		return nil, ErrNotAUser
	}
	if !paired {
		return &Route{}, nil
	}
	if job.Egress != 0 {
		return rt.pinned(ctx, user, job)
	}
	wait := job.Wait
	if wait == 0 {
		wait = rt.o.Wait
	}
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	told := false
	for {
		// Taken before looking, so a connection while looking isn't
		// missed.
		changed := rt.o.Hub.Changed()
		r, offline, err := rt.try(ctx, user, job)
		if r != nil || err != nil {
			return r, err
		}
		if !told {
			// The wait is what makes a job slow: say which Egress it
			// waits for, once.
			progress.Tell(ctx, progress.Report{Phase: progress.WaitingForEgress, Egress: offline, Wait: wait})
			told = true
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timeout.C:
			return nil, ErrNoneConnected
		case <-changed:
		case <-time.After(rt.o.Poll):
		}
	}
}

// inUse reports whether yt-dlp jobs leave through Egresses: one is paired
// and the Egress Feature switch is on. Otherwise they go direct.
func (rt *Router) inUse(ctx context.Context) (bool, error) {
	on, err := rt.o.Features.On(ctx, feature.Egress)
	if err != nil || !on {
		return false, err
	}
	return rt.o.Store.AnyEgress(ctx)
}

// try leases the first connected, unpaused Egress user may use and has
// quota left on. If there is none yet, it returns neither a Route nor an
// error but the name of the first it would use once online: the User's
// own before those shared with them.
func (rt *Router) try(ctx context.Context, user int64, job Job) (*Route, string, error) {
	now := time.Now()
	usable, err := rt.o.Store.UsableEgresses(ctx, user, now.Add(-quotaWindow))
	if err != nil {
		return nil, "", err
	}
	if len(usable) == 0 {
		return nil, "", ErrNoEgress
	}
	left, unpaused := 0, 0
	offline := ""
	for _, a := range usable {
		if used(a) {
			continue
		}
		left++
		if a.Paused {
			continue
		}
		unpaused++
		r, err := rt.lease(ctx, a.ID, use(user, job, now))
		if errors.Is(err, ErrOffline) {
			if offline == "" {
				offline = a.Name
			}
			continue
		}
		return r, "", err
	}
	switch {
	case left == 0:
		return nil, "", ErrQuotaUsed
	case unpaused == 0:
		return nil, "", ErrPaused
	}
	return nil, offline, nil
}

// pinned leases the one Egress job names, if user may use it.
func (rt *Router) pinned(ctx context.Context, user int64, job Job) (*Route, error) {
	now := time.Now()
	usable, err := rt.o.Store.UsableEgresses(ctx, user, now.Add(-quotaWindow))
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(usable, func(a store.EgressAccess) bool { return a.ID == job.Egress })
	switch {
	case i < 0:
		return nil, ErrNoEgress
	case used(usable[i]):
		return nil, ErrQuotaUsed
	case usable[i].Paused:
		return nil, ErrPaused
	}
	return rt.lease(ctx, job.Egress, use(user, job, now))
}

// use is the usage log's entry for user's job, started at now.
func use(user int64, job Job, now time.Time) store.EgressUse {
	return store.EgressUse{User: user, Purpose: job.Purpose, URL: job.URL, At: now}
}

// lease leases Egress id and starts u in its usage log.
func (rt *Router) lease(ctx context.Context, id int64, u store.EgressUse) (*Route, error) {
	l, err := rt.o.Hub.Lease(id)
	if err != nil {
		return nil, err
	}
	u.Egress = id
	use, err := rt.o.Store.StartEgressUse(ctx, u)
	if err != nil {
		l.Release()
		return nil, err
	}
	return &Route{lease: l, use: use, store: rt.o.Store, log: rt.o.Log}, nil
}

// used reports whether a share's quota is used up.
func used(a store.EgressAccess) bool {
	if a.Own {
		return false
	}
	return (a.Share.MaxDownloads > 0 && a.Downloads >= a.Share.MaxDownloads) ||
		(a.Share.MaxMB > 0 && a.Bytes >= int64(a.Share.MaxMB)*1e6)
}
