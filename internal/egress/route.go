package egress

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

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
// them. It never sends a job direct on a Host that has an Egress, nor
// through an Egress its User may not use.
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
	// Egress, if set, is the one Egress a Host job (the yt-dlp update's
	// check) uses whoever it belongs to. Such a job doesn't wait: it fails
	// with ErrOffline if the Egress isn't connected or is paused.
	Egress int64
	// Purpose names a Host job in the usage log, which otherwise names
	// the User.
	Purpose string
	// URL is what yt-dlp fetches, for the usage log.
	URL string
	// Wait overrides RouterOptions.Wait if not 0.
	Wait time.Duration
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
// come online if need be, until ctx ends or the wait is over. It is the
// one way into an Egress for a yt-dlp job.
func (rt *Router) Route(ctx context.Context, job Job) (*Route, error) {
	paired, err := rt.o.Store.AnyEgress(ctx)
	if err != nil {
		return nil, err
	}
	if job.Egress != 0 {
		if !paired {
			return &Route{}, nil
		}
		return rt.pinned(ctx, job)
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
	wait := job.Wait
	if wait == 0 {
		wait = rt.o.Wait
	}
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	for {
		// Taken before looking, so a connection while looking isn't
		// missed.
		changed := rt.o.Hub.Changed()
		r, err := rt.try(ctx, user, job)
		if r != nil || err != nil {
			return r, err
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

// try leases the first connected, unpaused Egress user may use and has
// quota left on. It returns neither a Route nor an error if there is
// none yet.
func (rt *Router) try(ctx context.Context, user int64, job Job) (*Route, error) {
	now := time.Now()
	usable, err := rt.o.Store.UsableEgresses(ctx, user, now.Add(-quotaWindow))
	if err != nil {
		return nil, err
	}
	if len(usable) == 0 {
		return nil, ErrNoEgress
	}
	left := 0
	for _, a := range usable {
		if used(a) {
			continue
		}
		left++
		if a.Paused {
			continue
		}
		r, err := rt.lease(ctx, a.ID, store.EgressUse{User: user, URL: job.URL, At: now})
		if errors.Is(err, ErrOffline) {
			continue
		}
		return r, err
	}
	if left == 0 {
		return nil, ErrQuotaUsed
	}
	return nil, nil
}

// pinned leases the one Egress a Host job names.
func (rt *Router) pinned(ctx context.Context, job Job) (*Route, error) {
	e, err := rt.o.Store.Egress(ctx, job.Egress)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNoEgress
	}
	if err != nil {
		return nil, err
	}
	if e.Paused {
		return nil, ErrOffline
	}
	return rt.lease(ctx, e.ID, store.EgressUse{Who: job.Purpose, URL: job.URL, At: time.Now()})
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
