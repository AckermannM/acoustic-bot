package egress_test

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// fixture is a Host's database and Hub, with Users who pair and share
// Egresses, and a Router that picks among them.
type fixture struct {
	t      *testing.T
	db     *store.Store
	hub    *egress.Hub
	router *egress.Router
	// switches are the Host's Feature switches, which the Router asks
	// whether Egresses are on.
	switches *feature.Switches

	hasOwner bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	hub, _ := newHub(t)
	switches := feature.New(db, feature.Overrides{})
	router := egress.NewRouter(egress.RouterOptions{Store: db, Hub: hub, Features: switches.On})
	return &fixture{t: t, db: db, hub: hub, router: router, switches: switches}
}

// user adds a User; the first is the Host's Owner.
func (f *fixture) user(name string) int64 {
	f.t.Helper()
	ctx := f.t.Context()
	create := f.db.CreateUser
	if !f.hasOwner {
		create, f.hasOwner = f.db.CreateFirstOwner, true
	}
	u, err := create(ctx, name, "h", time.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	return u.ID
}

// paired pairs an Egress for owner, not yet connected.
func (f *fixture) paired(owner int64, name string) int64 {
	f.t.Helper()
	ctx := f.t.Context()
	token, _, err := f.db.CreateEgressPairing(ctx, owner, name, time.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	e, _, err := f.db.PairEgress(ctx, token, time.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	return e.ID
}

// online connects Egress id to the Hub from a home that greets with name.
func (f *fixture) online(id int64, name string) (disconnect func()) {
	f.t.Helper()
	disconnect, _ = pair(f.t, f.hub, id, newHome(f.t, name))
	return disconnect
}

// via says which home a Route's connections leave from: "direct" for
// none.
func via(t *testing.T, r *egress.Route) string {
	t.Helper()
	if r.Proxy() == "" {
		return "direct"
	}
	c, err := socksDial(t, r.Proxy(), "media.googlevideo.com:443")
	if err != nil {
		t.Fatalf("dial through the Route: %v", err)
	}
	defer c.Close()
	return greeting(t, c)
}

// share shares Egress id with user, without a quota.
func (f *fixture) share(id, user int64) {
	f.t.Helper()
	if err := f.db.ShareEgress(f.t.Context(), store.EgressShare{Egress: id, User: user}); err != nil {
		f.t.Fatal(err)
	}
}

// route routes job and says which home its traffic leaves from.
func (f *fixture) route(job egress.Job) (string, error) {
	f.t.Helper()
	r, err := f.router.Route(f.t.Context(), job)
	if err != nil {
		return "", err
	}
	defer r.Done(f.t.Context())
	return via(f.t, r), nil
}

func TestAJobUsesTheRequestersOwnEgressFirst(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	bobs := f.paired(bob, "Bob's")
	alices := f.paired(alice, "Alice's")
	f.share(alices, bob)
	f.online(alices, "alice")
	f.online(bobs, "bob")

	if got, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x"}); err != nil || got != "hello from bob" {
		t.Errorf("bob's job: %q, %v; want through his own Egress", got, err)
	}
}

func TestAJobUsesAnEgressSharedWithTheRequester(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	alices := f.paired(alice, "Alice's")
	f.share(alices, bob)
	f.online(alices, "alice")

	if got, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x"}); err != nil || got != "hello from alice" {
		t.Errorf("bob's job: %q, %v; want through alice's shared Egress", got, err)
	}
}

func TestOnAHostWithNoEgressJobsGoDirect(t *testing.T) {
	f := newFixture(t)
	alice := f.user("alice")
	r, err := f.router.Route(t.Context(), egress.Job{User: alice, URL: "https://youtu.be/x"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Done(t.Context())
	if got := via(t, r); got != "direct" {
		t.Errorf("the job goes %s, want direct", got)
	}
}

// egressesOn turns the Egress Feature switch on or off.
func (f *fixture) egressesOn(on bool) {
	f.t.Helper()
	if err := f.switches.Set(f.t.Context(), feature.Egress, on); err != nil {
		f.t.Fatal(err)
	}
}

func TestWithEgressesOffJobsGoDirectAndBackThroughTheEgressOnceOn(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	alices := f.paired(alice, "Alice's")
	f.share(alices, bob)
	f.online(alices, "alice")
	f.egressesOn(false)

	for _, job := range []egress.Job{
		{User: bob, URL: "https://youtu.be/x"},
		{Origin: bob, URL: "https://youtu.be/x"},
		// Pinned, as the yt-dlp update check's.
		{User: alice, Egress: alices, URL: egress.CheckURL},
	} {
		if got, err := f.route(job); err != nil || got != "direct" {
			t.Errorf("off, job %+v: %q, %v; want direct", job, got, err)
		}
	}
	if _, err := f.route(egress.Job{URL: "https://youtu.be/x"}); !errors.Is(err, egress.ErrNotAUser) {
		t.Errorf("off, a Guest's job: err = %v, want ErrNotAUser", err)
	}

	f.egressesOn(true)
	if got, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x"}); err != nil || got != "hello from alice" {
		t.Errorf("on again, bob's job: %q, %v; want through alice's shared Egress", got, err)
	}
}

func TestARequesterWithNoEgressIsRefused(t *testing.T) {
	f := newFixture(t)
	// alice is the Host's Owner: she sees bob's Egress but may not use it.
	alice, bob := f.user("alice"), f.user("bob")
	f.online(f.paired(bob, "Bob's"), "bob")

	_, err := f.route(egress.Job{User: alice, URL: "https://youtu.be/x"})
	if !errors.Is(err, egress.ErrNoEgress) || err.Error() != "no egress available to you" {
		t.Errorf("alice's job: err = %v, want ErrNoEgress", err)
	}
}

func TestGuestsCantStartJobsEvenOnAHostWithNoEgress(t *testing.T) {
	f := newFixture(t)
	if _, err := f.route(egress.Job{URL: "https://youtu.be/x"}); !errors.Is(err, egress.ErrNotAUser) {
		t.Errorf("a Guest's job, no Egress: err = %v, want ErrNotAUser", err)
	}
	f.online(f.paired(f.user("alice"), "Alice's"), "alice")
	if _, err := f.route(egress.Job{URL: "https://youtu.be/x"}); !errors.Is(err, egress.ErrNotAUser) {
		t.Errorf("a Guest's job: err = %v, want ErrNotAUser", err)
	}
}

func TestAJobWithoutARequesterUsesTheOriginalRequestersEgresses(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	f.online(f.paired(alice, "Alice's"), "alice")
	f.online(f.paired(bob, "Bob's"), "bob")

	if got, err := f.route(egress.Job{Origin: bob, URL: "https://youtu.be/x"}); err != nil || got != "hello from bob" {
		t.Errorf("re-download of bob's item: %q, %v; want through bob's Egress", got, err)
	}
}

func TestAJobWaitsForTheRequestersEgressToComeOnline(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	f.online(f.paired(alice, "Alice's"), "alice")
	bobs := f.paired(bob, "Bob's")

	type result struct {
		via string
		err error
	}
	done := make(chan result, 1)
	go func() {
		got, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x"})
		done <- result{got, err}
	}()
	select {
	case r := <-done:
		t.Fatalf("the job ended before bob's Egress was online: %+v", r)
	case <-time.After(50 * time.Millisecond):
	}
	f.online(bobs, "bob")
	select {
	case r := <-done:
		if r.err != nil || r.via != "hello from bob" {
			t.Errorf("bob's job: %q, %v; want through his Egress once online", r.via, r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the job kept waiting after bob's Egress came online")
	}
}

func TestAJobThatWaitsSaysWhichEgressItWaitsFor(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	f.online(f.paired(alice, "Alice's"), "alice")
	bobs := f.paired(bob, "Bob's")

	reports := make(chan progress.Report, 10)
	ctx := progress.With(t.Context(), func(r progress.Report) { reports <- r })
	done := make(chan error, 1)
	go func() {
		r, err := f.router.Route(ctx, egress.Job{User: bob, URL: "https://youtu.be/x", Wait: time.Minute})
		if err == nil {
			r.Done(t.Context())
		}
		done <- err
	}()
	select {
	case r := <-reports:
		want := progress.Report{Phase: progress.WaitingForEgress, Egress: "Bob's", Wait: time.Minute}
		if r != want {
			t.Errorf("report = %+v, want %+v", r, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the job didn't say it waits")
	}
	f.online(bobs, "bob")
	if err := <-done; err != nil {
		t.Fatalf("bob's job: %v", err)
	}
	if len(reports) != 0 {
		t.Errorf("more reports: %+v, want one while waiting", <-reports)
	}
}

func TestAJobThatNeedNotWaitSaysNothing(t *testing.T) {
	f := newFixture(t)
	bob := f.user("bob")
	f.online(f.paired(bob, "Bob's"), "bob")
	var got []progress.Report
	ctx := progress.With(t.Context(), func(r progress.Report) { got = append(got, r) })
	r, err := f.router.Route(ctx, egress.Job{User: bob, URL: "https://youtu.be/x"})
	if err != nil {
		t.Fatal(err)
	}
	r.Done(t.Context())
	if len(got) != 0 {
		t.Errorf("reports = %+v, want none", got)
	}
}

func TestAJobWhoseEgressesStayOfflineFailsAndNeverGoesElsewhere(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	// alice's Egress is online, but not bob's, nor any shared with him.
	f.online(f.paired(alice, "Alice's"), "alice")
	f.paired(bob, "Bob's")

	start := time.Now()
	_, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x", Wait: 100 * time.Millisecond})
	if !errors.Is(err, egress.ErrNoneConnected) {
		t.Errorf("bob's job: err = %v, want ErrNoneConnected", err)
	}
	if waited := time.Since(start); waited < 100*time.Millisecond {
		t.Errorf("failed after %v, want after the 100ms wait", waited)
	}
}

func TestAPausedEgressCarriesNoNewJob(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	alices, bobs := f.paired(alice, "Alice's"), f.paired(bob, "Bob's")
	f.share(alices, bob)
	f.online(alices, "alice")
	f.online(bobs, "bob")
	if err := f.db.SetEgressPaused(t.Context(), bobs, true); err != nil {
		t.Fatal(err)
	}
	if got, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x"}); err != nil || got != "hello from alice" {
		t.Errorf("bob's job with his own paused: %q, %v; want through alice's", got, err)
	}
	if err := f.db.SetEgressPaused(t.Context(), alices, true); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x"}); !errors.Is(err, egress.ErrPaused) {
		t.Errorf("bob's job with both paused: err = %v, want ErrPaused", err)
	}
	if waited := time.Since(start); waited > time.Second {
		t.Errorf("waited %v with every Egress paused, want no wait: only a person resumes one", waited)
	}
}

func TestAJobWaitsForAnOfflineEgressEvenIfAnotherIsPaused(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	alices := f.paired(alice, "Alice's")
	f.paired(bob, "Bob's")
	f.share(alices, bob)
	f.online(alices, "alice")
	if err := f.db.SetEgressPaused(t.Context(), alices, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x", Wait: 50 * time.Millisecond}); !errors.Is(err, egress.ErrNoneConnected) {
		t.Errorf("bob's own offline, alice's paused: err = %v, want ErrNoneConnected", err)
	}
}

func TestARevokedShareIsNoLongerUsed(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	alices := f.paired(alice, "Alice's")
	f.share(alices, bob)
	f.online(alices, "alice")
	if err := f.db.UnshareEgress(t.Context(), alices, bob); err != nil {
		t.Fatal(err)
	}
	if _, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x"}); !errors.Is(err, egress.ErrNoEgress) {
		t.Errorf("bob's job after the share was revoked: err = %v, want ErrNoEgress", err)
	}
}

// download runs a job for user that fetches n bytes' worth through its
// Route.
func (f *fixture) download(user int64, url string, n int) (*egress.Route, error) {
	f.t.Helper()
	r, err := f.router.Route(f.t.Context(), egress.Job{User: user, URL: url})
	if err != nil {
		return nil, err
	}
	c, err := socksDial(f.t, r.Proxy(), "media.googlevideo.com:443")
	if err != nil {
		f.t.Fatal(err)
	}
	greeting(f.t, c)
	if _, err := c.Write(make([]byte, n)); err != nil {
		f.t.Fatal(err)
	}
	if _, err := io.ReadFull(c, make([]byte, n)); err != nil {
		f.t.Fatal(err)
	}
	c.Close()
	return r, nil
}

func TestASharesQuotaOfDownloadsPerDay(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	alices := f.paired(alice, "Alice's")
	f.online(alices, "alice")
	if err := f.db.ShareEgress(t.Context(), store.EgressShare{Egress: alices, User: bob, MaxDownloads: 2}); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if _, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x"}); err != nil {
			t.Fatalf("bob's download %d: %v", i+1, err)
		}
	}
	if _, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x"}); !errors.Is(err, egress.ErrQuotaUsed) {
		t.Errorf("bob's third download: err = %v, want ErrQuotaUsed", err)
	}
	// The quota is the share's: alice's own use is unlimited.
	for i := range 3 {
		if _, err := f.route(egress.Job{User: alice, URL: "https://youtu.be/x"}); err != nil {
			t.Fatalf("alice's download %d: %v", i+1, err)
		}
	}
}

func TestASharesQuotaOfMBPerDay(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	alices := f.paired(alice, "Alice's")
	f.online(alices, "alice")
	if err := f.db.ShareEgress(t.Context(), store.EgressShare{Egress: alices, User: bob, MaxMB: 1}); err != nil {
		t.Fatal(err)
	}
	r, err := f.download(bob, "https://youtu.be/big", 600_000)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return r.Bytes() >= 1_200_000 })
	r.Done(t.Context())
	if _, err := f.route(egress.Job{User: bob, URL: "https://youtu.be/x"}); !errors.Is(err, egress.ErrQuotaUsed) {
		t.Errorf("bob's download past 1 MB: err = %v, want ErrQuotaUsed", err)
	}
}

func TestTheUsageLogSaysWhoFetchedWhatWhenAndHowMuch(t *testing.T) {
	f := newFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	alices := f.paired(alice, "Alice's")
	f.share(alices, bob)
	f.online(alices, "alice")

	before := time.Now().Add(-time.Second)
	r, err := f.download(bob, "https://youtu.be/song", 1000)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return r.Bytes() > 2000 })
	bytes := r.Bytes()
	r.Done(t.Context())

	uses, err := f.db.EgressUses(t.Context(), alices)
	if err != nil {
		t.Fatal(err)
	}
	if len(uses) != 1 {
		t.Fatalf("usage log = %+v, want one job", uses)
	}
	u := uses[0]
	if u.User != bob || u.Who != "bob" || u.URL != "https://youtu.be/song" || u.Bytes != bytes || u.At.Before(before) || u.At.After(time.Now()) {
		t.Errorf("usage = %+v, want bob's job for https://youtu.be/song of %d bytes, just now", u, bytes)
	}
}

func TestAJobForOneEgressUsesItIfItsUserMayOrNone(t *testing.T) {
	f := newFixture(t)
	alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")
	check := egress.Job{User: alice, Egress: 1, Purpose: "yt-dlp update", URL: "https://youtu.be/check"}
	if got, err := f.route(check); err != nil || got != "direct" {
		t.Errorf("on a Host with no Egress: %q, %v; want direct", got, err)
	}

	f.paired(alice, "Alice's")
	bobs := f.paired(bob, "Bob's")
	f.online(bobs, "bob")
	check.Egress = bobs
	// alice is the Host's Owner, yet uses bob's only once he shares it.
	if _, err := f.route(check); !errors.Is(err, egress.ErrNoEgress) {
		t.Errorf("alice with bob's not shared: err = %v, want ErrNoEgress", err)
	}
	if _, err := f.route(egress.Job{Egress: bobs, URL: "https://youtu.be/check"}); !errors.Is(err, egress.ErrNotAUser) {
		t.Errorf("nobody's job: err = %v, want ErrNotAUser", err)
	}
	f.share(bobs, alice)
	if got, err := f.route(check); err != nil || got != "hello from bob" {
		t.Errorf("alice with bob's shared: %q, %v; want through bob's", got, err)
	}
	if got, err := f.route(egress.Job{User: bob, Egress: bobs, URL: "https://youtu.be/check"}); err != nil || got != "hello from bob" {
		t.Errorf("bob with his own: %q, %v; want through bob's", got, err)
	}
	uses, err := f.db.EgressUses(t.Context(), bobs)
	if err != nil || len(uses) != 2 || uses[1].Who != "alice (yt-dlp update)" || uses[1].User != alice || uses[0].Who != "bob" {
		t.Errorf("bob's usage log = %+v, %v; want alice's check, then bob's", uses, err)
	}

	carols := f.paired(carol, "Carol's")
	start := time.Now()
	if _, err := f.route(egress.Job{User: carol, Egress: carols}); !errors.Is(err, egress.ErrOffline) {
		t.Errorf("carol's offline: err = %v, want ErrOffline", err)
	}
	if waited := time.Since(start); waited > time.Second {
		t.Errorf("waited %v for an offline Egress, want no wait", waited)
	}
	f.online(carols, "carol")
	if err := f.db.SetEgressPaused(t.Context(), carols, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.route(egress.Job{User: carol, Egress: carols}); !errors.Is(err, egress.ErrPaused) {
		t.Errorf("carol's paused: err = %v, want ErrPaused", err)
	}
}
