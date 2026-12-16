// Package linkjobs runs every link request, from the web and from chat,
// to play a link as Streams or save it to the Library, as a Link job: one
// with an ID, an owner (the User who asked), a phase that says why it is
// slow, and Cancel. The Streamer and the Downloader underneath keep their
// jobs (yt-dlp, the Stream cache, the Library); they and the Router tell
// a job which phase it is in through package progress.
//
// A job can be asked to offer playlists (the web does; chat doesn't): one
// that reads a playlist then stops in progress.Offered, with the
// playlist's name and size, holds what it read for Hold, and carries on
// from it once its owner confirms it, or reads the link again after.
//
// Link jobs live in memory only, like the Queue: a job is listed while it
// runs or waits to be confirmed, and forgotten once it ends. An offer
// waits until it is confirmed or cancelled, however long: past Hold it
// keeps only what it needs to read its link again.
package linkjobs

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/streams"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// Why Cancel and Confirm refuse. Their texts are fit to show the caller.
var (
	ErrNoJob    = errors.New("there is no such link job running")
	ErrNotYours = errors.New("only whoever started a link job, or an Owner, may cancel it")
	// ErrNotYourOffer refuses to confirm another User's job, even to an
	// Owner: confirming plays or saves on the asker's behalf.
	ErrNotYourOffer = errors.New("only whoever started a link job may confirm it")
	// ErrNotOffered refuses to confirm a job that runs.
	ErrNotOffered = errors.New("that link job isn't waiting for a confirmation")
	// ErrNothingElse fails a playlist Stream whose only item was skipped
	// (Playlists.Skip).
	ErrNothingElse = errors.New("that playlist has nothing in it but the video that played already")
)

// Hold is how long an offered job holds the playlist it read: confirmed
// later, it reads the link again, for a current listing.
const Hold = 5 * time.Minute

// forgetAfter is how long a playlist save that ended is kept for, for
// an Instance that still waits for one of its items.
const forgetAfter = time.Hour

// Streams turns links into Streams; *streams.Streamer is one. Their
// errors are fit to show whoever asked.
type Streams interface {
	// Look finds the Stream link stands for, as user asks for it,
	// fetched; or for a playlist its Listing, with nothing fetched.
	Look(ctx context.Context, link string, user int64) (streams.Found, error)
	// Start fetches the first of a Listing's Streams and gives them all.
	Start(ctx context.Context, l *streams.Listing) ([]instance.Track, error)
}

// Saves saves links to the Library; *downloads.Downloader is one. Their
// errors are fit to show whoever asked.
type Saves interface {
	// Look saves what link holds to the Library for user, unless it is
	// a new playlist: then it gives its Listing, with nothing saved.
	Look(ctx context.Context, link string, user int64, perms access.Set) (downloads.Result, *downloads.Listing, error)
	// BeginPlaylist starts saving a Listing for user: it makes its
	// Library Playlist, empty.
	BeginPlaylist(ctx context.Context, l *downloads.Listing, user int64) (*downloads.PlaylistSave, error)
	// SaveItem saves the i-th of the Listing's Entries and adds it to the
	// Playlist; downloads.ErrOff once downloading links is off.
	SaveItem(ctx context.Context, s *downloads.PlaylistSave, i int) (store.Track, bool, error)
}

// Queue is where a playlist save's items wait, as pending items
// (instance.Track.Pending), until they are saved: the Instances.
// *instance.Manager is one.
type Queue interface {
	// Saved makes the job's pending items from link the Track t.
	Saved(job int64, link string, t instance.Track)
	// Unpend removes the job's pending items from link, which failed.
	Unpend(job int64, link string)
	// ForgetPending removes the job's pending items, but those from
	// keep.
	ForgetPending(job int64, keep string)
}

// Place queues a playlist save's pending items, in playlist order, as
// whoever asked for the save wants: the first played now, or all at the
// end of the Queue. A save calls it once it began, before it downloads
// anything.
type Place func(pending []instance.Track) error

// Options configures Jobs.
type Options struct {
	// Streams, if set, plays links as Streams.
	Streams Streams
	// Saves, if set, saves links to the Library.
	Saves Saves
	// Queue, if set, hears of each pending item a playlist save saves,
	// fails or drops.
	Queue Queue
	// Playable gives a saved Track as Instances play it.
	Playable func(store.Track) (instance.Track, error)
	// Now is the clock; time.Now if nil.
	Now func() time.Time
	Log *slog.Logger
}

// Kind is what a Link job does with its link.
type Kind string

const (
	// Stream plays a link as Streams.
	Stream Kind = "stream"
	// Save saves a link to the Library.
	Save Kind = "save"
)

// Playlists says what a job does once it has read a playlist.
type Playlists struct {
	// Offer stops at a playlist and offers it, to be confirmed
	// (Jobs.Confirm) or cancelled; else the job carries on at once.
	Offer bool
	// Skip is a link to a video handled already, such as the one a link
	// named besides its playlist, that played: the playlist's item of
	// that video (ytdlp.SameVideo) isn't queued, nor counted in the
	// offer. A save still adds it to the Library Playlist. "" skips none.
	Skip string
}

var (
	// TakePlaylists carries on with a playlist at once, as chat does.
	TakePlaylists = Playlists{}
	// OfferPlaylists stops at a playlist and offers it, as the web does.
	OfferPlaylists = Playlists{Offer: true}
)

// Skipping is p, skipping the playlist's item of the video link names.
func (p Playlists) Skipping(link string) Playlists {
	p.Skip = link
	return p
}

// skips reports whether p skips the item from link.
func (p Playlists) skips(link string) bool {
	return p.Skip != "" && ytdlp.SameVideo(p.Skip, link)
}

// look is a job's work on the job's context. One that finds a playlist
// gives an Outcome with its Offer, and carry: the rest of the work, from
// what it read.
type look func(ctx context.Context) (out Outcome, carry step, err error)

// step is the rest of a job's work: for job, whose pending items, if
// any, place queues.
type step func(ctx context.Context, job *Job, place Place) (Outcome, error)

// offer is an offered job, and what it read when.
type offer struct {
	job  *Job
	at   time.Time
	look look
	// carry is the rest of the work from what was read; nil once held
	// for longer than Hold.
	carry step
}

// Jobs runs Link jobs and lists those that run.
type Jobs struct {
	o Options

	mu   sync.Mutex
	last int64
	// jobs are those that run, offers those that wait to be confirmed.
	jobs   map[int64]*Job
	offers map[int64]*offer
	// saves are the playlist saves that run, and for a while those that
	// ended, by job ID: an Instance may still wait for one of their
	// items.
	saves map[int64]*save

	// watchers watch a User's jobs, by User.
	wmu      sync.Mutex
	watchers map[int64]map[*Watcher]bool
}

// New returns Jobs that run on o's Streams and Saves.
func New(o Options) *Jobs {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Jobs{o: o, jobs: map[int64]*Job{}, offers: map[int64]*offer{}, saves: map[int64]*save{}, watchers: map[int64]map[*Watcher]bool{}}
}

// CanStream reports whether these Jobs play links as Streams.
func (j *Jobs) CanStream() bool { return j != nil && j.o.Streams != nil }

// CanSave reports whether these Jobs save links to the Library.
func (j *Jobs) CanSave() bool { return j != nil && j.o.Saves != nil }

// Stream starts a job that turns link into Streams for user: one, or a
// playlist's first items, the first fetched so that it can play at once.
// p says whether a playlist is offered first. The job runs until it ends
// or is offered, ctx ends or it is cancelled.
func (j *Jobs) Stream(ctx context.Context, link string, user int64, p Playlists) *Job {
	return j.start(ctx, Stream, link, user, p, nil, func(ctx context.Context) (Outcome, step, error) {
		found, err := j.o.Streams.Look(ctx, link, user)
		l := found.Listing
		if err != nil || l == nil {
			return Outcome{Tracks: found.Tracks, List: found.List}, nil, err
		}
		rest := *l
		rest.Tracks = slices.DeleteFunc(slices.Clone(l.Tracks), func(t instance.Track) bool { return p.skips(t.URL) })
		skipped := len(l.Tracks) - len(rest.Tracks)
		if len(rest.Tracks) == 0 {
			return Outcome{}, nil, ErrNothingElse
		}
		carry := func(ctx context.Context, _ *Job, _ Place) (Outcome, error) {
			tracks, err := j.o.Streams.Start(ctx, &rest)
			return Outcome{Tracks: tracks}, err
		}
		return Outcome{Offer: &progress.Playlist{Name: l.Name, Items: l.Items, Count: len(rest.Tracks), Skipped: skipped}}, carry, nil
	})
}

// Save starts a job that saves what link holds to the Library for user,
// whose Permissions are perms. p says whether a playlist is offered
// first.
//
// One item it saves, and the job ends once it is saved. A playlist it
// saves item by item, in the background (see Saving playlists); place,
// if not nil, queues its pending items, unless it is offered first: then
// Confirm's place does. The job runs until it ends or is offered, ctx
// ends or it is cancelled.
func (j *Jobs) Save(ctx context.Context, link string, user int64, perms access.Set, p Playlists, place Place) *Job {
	return j.start(ctx, Save, link, user, p, place, func(ctx context.Context) (Outcome, step, error) {
		res, l, err := j.o.Saves.Look(ctx, link, user, perms)
		if err != nil || l == nil {
			return Outcome{Saved: res, List: res.List}, nil, err
		}
		offer := l.Playlist
		for _, e := range l.Entries {
			if p.skips(e.Link) {
				offer.Count--
				offer.Skipped++
			}
		}
		carry := func(ctx context.Context, job *Job, place Place) (Outcome, error) {
			return j.savePlaylist(ctx, job, l, user, p, place)
		}
		return Outcome{Offer: &offer}, carry, nil
	})
}

// Get returns the job with that ID, running or offered.
func (j *Jobs) Get(id int64) (*Job, bool) {
	if j == nil {
		return nil, false
	}
	j.forgetOld()
	j.mu.Lock()
	defer j.mu.Unlock()
	if job, ok := j.jobs[id]; ok {
		return job, true
	}
	if o, ok := j.offers[id]; ok {
		return o.job, true
	}
	return nil, false
}

// Cancel cancels the job with that ID, running or offered, for the User
// by, who may if it is theirs or if they are an Owner.
func (j *Jobs) Cancel(id, by int64, owner bool) error {
	job, ok := j.Get(id)
	if !ok {
		return ErrNoJob
	}
	if job.owner != by && !owner {
		return ErrNotYours
	}
	job.Cancel()
	return nil
}

// Confirm carries on the offered job of that ID and kind for the User by,
// whose it must be, on ctx: from the playlist it read, within Hold, or
// else after reading its link again. A save's place, if not nil, queues
// its pending items. A save is refused with a SavingError while another
// playlist save of by's runs; its offer waits on. It runs until it ends, ctx ends or it is cancelled;
// its Wait gives its outcome.
func (j *Jobs) Confirm(ctx context.Context, id, by int64, kind Kind, place Place) (*Job, error) {
	j.forgetOld()
	j.mu.Lock()
	o, ok := j.offers[id]
	if !ok || o.job.kind != kind {
		job, running := j.jobs[id]
		j.mu.Unlock()
		if running && job.kind == kind {
			return nil, ErrNotOffered
		}
		return nil, ErrNoJob
	}
	if o.job.owner != by {
		j.mu.Unlock()
		return nil, ErrNotYourOffer
	}
	if kind == Save {
		// Refused, the offer waits on, to be confirmed once the other
		// save ended or was cancelled.
		if err := j.savingLocked(by); err != nil {
			j.mu.Unlock()
			return nil, err
		}
	}
	delete(j.offers, id)
	j.jobs[id] = o.job
	carry := o.carry
	if j.o.Now().Sub(o.at) > Hold {
		carry = nil
	}
	j.mu.Unlock()

	o.job.resume()
	j.run(ctx, o.job, TakePlaylists, place, func(ctx context.Context) (Outcome, step, error) {
		if carry == nil {
			return o.look(ctx)
		}
		return Outcome{}, carry, nil
	})
	return o.job, nil
}

// start lists a new job and runs it.
func (j *Jobs) start(ctx context.Context, kind Kind, link string, user int64, p Playlists, place Place, run look) *Job {
	j.forgetOld()
	j.mu.Lock()
	j.last++
	job := &Job{jobs: j, id: j.last, owner: user, kind: kind, link: link, done: make(chan struct{}), settled: make(chan struct{}), more: make(chan struct{})}
	j.jobs[job.id] = job
	j.mu.Unlock()
	job.states = []State{job.stateFor(progress.Report{Phase: progress.Starting}, nil)}
	j.publish(job.states[0])
	j.run(ctx, job, p, place, run)
	return job
}

// run carries out a listed job's work on a context of its own, which ctx
// ends: it ends the job, or offers it if p says so and the work found a
// playlist. place is for the rest of the work.
func (j *Jobs) run(ctx context.Context, job *Job, p Playlists, place Place, run look) {
	ctx, cancel := context.WithCancel(ctx)
	job.mu.Lock()
	job.cancel = cancel
	job.mu.Unlock()
	ctx = progress.With(ctx, job.tell)
	go func() {
		defer cancel()
		out, carry, err := run(ctx)
		if err == nil && carry != nil {
			if p.Offer && j.offer(job, run, carry) {
				job.offered(*out.Offer)
				return
			}
			out, err = carry(ctx, job, place)
		}
		end := progress.Done
		switch {
		case errors.Is(err, context.Canceled):
			end = progress.Cancelled
		case err != nil:
			end = progress.Failed
			j.o.Log.Info("a link job failed", "job", job.id, "kind", job.kind, "url", job.link, "err", err)
		}
		j.mu.Lock()
		delete(j.jobs, job.id)
		j.mu.Unlock()
		job.end(end, out, err)
	}()
}

// offer moves a running job to the offers, holding look and carry; false
// if it was cancelled meanwhile.
func (j *Jobs) offer(job *Job, look look, carry step) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	job.mu.Lock()
	cancelled := job.cancelled
	job.mu.Unlock()
	if cancelled {
		return false
	}
	delete(j.jobs, job.id)
	j.offers[job.id] = &offer{job: job, at: j.o.Now(), look: look, carry: carry}
	return true
}

// withdraw takes job from the offers; false if it isn't offered.
func (j *Jobs) withdraw(job *Job) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if o, ok := j.offers[job.id]; !ok || o.job != job {
		return false
	}
	delete(j.offers, job.id)
	return true
}

// forgetOld lets go of the listings offers hold for longer than Hold
// (they keep their look, to read their link again once confirmed), and
// of the playlist saves that ended more than forgetAfter ago.
func (j *Jobs) forgetOld() {
	now := j.o.Now()
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, o := range j.offers {
		if now.Sub(o.at) > Hold {
			o.carry = nil
		}
	}
	for id, s := range j.saves {
		if s.endedBefore(now.Add(-forgetAfter)) {
			delete(j.saves, id)
		}
	}
}

// Watch returns a Watcher of the jobs of user. Close it when done.
func (j *Jobs) Watch(user int64) *Watcher {
	w := &Watcher{jobs: j, user: user, c: make(chan struct{}, 1)}
	if j == nil {
		return w
	}
	j.wmu.Lock()
	defer j.wmu.Unlock()
	if j.watchers[user] == nil {
		j.watchers[user] = map[*Watcher]bool{}
	}
	j.watchers[user][w] = true
	return w
}

// publish hands s to the Watchers of its job's owner.
func (j *Jobs) publish(s State) {
	j.wmu.Lock()
	defer j.wmu.Unlock()
	for w := range j.watchers[s.Owner] {
		w.add(s)
	}
}

// Watcher hears of every state of one User's jobs, in the order each job
// enters them, from when it starts watching. It keeps them until taken,
// so a slow reader misses none.
type Watcher struct {
	jobs *Jobs
	user int64
	c    chan struct{}

	mu     sync.Mutex
	states []State
}

// C has a value when there are states to take. A nil Watcher's never
// has one.
func (w *Watcher) C() <-chan struct{} {
	if w == nil {
		return nil
	}
	return w.c
}

// States takes the states heard of since it was last called. A nil
// Watcher has none.
func (w *Watcher) States() []State {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.states
	w.states = nil
	return out
}

// Close stops watching.
func (w *Watcher) Close() {
	if w.jobs == nil {
		return
	}
	w.jobs.wmu.Lock()
	defer w.jobs.wmu.Unlock()
	delete(w.jobs.watchers[w.user], w)
	if len(w.jobs.watchers[w.user]) == 0 {
		delete(w.jobs.watchers, w.user)
	}
}

func (w *Watcher) add(s State) {
	w.mu.Lock()
	w.states = append(w.states, s)
	w.mu.Unlock()
	select {
	case w.c <- struct{}{}:
	default:
	}
}

// Outcome is what a job that is done gives.
type Outcome struct {
	// Tracks are a Stream job's Streams.
	Tracks []instance.Track
	// Saved is what a save job saved.
	Saved downloads.Result
	// Queued says a playlist save queued its items itself, as pending
	// items, through its Place: whoever waits for it mustn't play its
	// Tracks again.
	Queued bool
	// Offer is the playlist an offered job read; nil for one that ended.
	Offer *progress.Playlist
	// List is the playlist the link named besides its one item, which
	// the lookup didn't expand (ytdlp.Info.List), for the answer to say
	// how to queue all of it; "" if none.
	List string
}

// State is a job's phase, and what goes with it, at one time.
type State struct {
	ID    int64
	Owner int64
	Link  string
	Kind  Kind
	// Report is the phase and its details. It keeps the details of the
	// phases before, such as a playlist's name once read.
	progress.Report
	// Err is why a failed job failed.
	Err error
}

// Job is one Link job.
type Job struct {
	jobs  *Jobs
	id    int64
	owner int64
	kind  Kind
	link  string
	// done closes when the job ends.
	done chan struct{}

	mu sync.Mutex
	// cancel ends the context the job runs on now; cancelled says Cancel
	// was called.
	cancel    context.CancelFunc
	cancelled bool
	// settled closes when the job ends or is offered.
	settled chan struct{}
	// states are every state the job was in, in order.
	states []State
	// more closes when a state is added.
	more chan struct{}
	out  Outcome
	err  error
}

// ID is the job's ID, unique among the Host's jobs until it restarts.
func (job *Job) ID() int64 { return job.id }

// Owner is the User who asked for the job.
func (job *Job) Owner() int64 { return job.owner }

// Link is the link the job plays or saves.
func (job *Job) Link() string { return job.link }

// Kind is what the job does with its link.
func (job *Job) Kind() Kind { return job.kind }

// State returns the job's current state.
func (job *Job) State() State {
	job.mu.Lock()
	defer job.mu.Unlock()
	return job.states[len(job.states)-1]
}

// Since returns the states the job was in from the from-th on, in order,
// and a channel that closes when there is another. Followers that keep
// count see every state, however slow they are.
func (job *Job) Since(from int) ([]State, <-chan struct{}) {
	job.mu.Lock()
	defer job.mu.Unlock()
	if from > len(job.states) {
		from = len(job.states)
	}
	return append([]State(nil), job.states[from:]...), job.more
}

// Done closes when the job has ended.
func (job *Job) Done() <-chan struct{} { return job.done }

// Wait waits until the job ends or is offered, or ctx ends, and returns
// its outcome: an offered job's has the Offer. A cancelled job's error
// is context.Canceled.
func (job *Job) Wait(ctx context.Context) (Outcome, error) {
	job.mu.Lock()
	settled := job.settled
	job.mu.Unlock()
	select {
	case <-settled:
	case <-ctx.Done():
		return Outcome{}, ctx.Err()
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	return job.out, job.err
}

// Cancel ends the job: yt-dlp stops, and its Route is released. An
// offered job lets go of what it read.
func (job *Job) Cancel() {
	if job.jobs.withdraw(job) {
		job.end(progress.Cancelled, Outcome{}, context.Canceled)
		return
	}
	job.mu.Lock()
	job.cancelled = true
	job.mu.Unlock()
	job.interrupt()
}

// interrupt ends the context the job runs on now, as Cancel does, but
// leaves it to the work to say how the job ended.
func (job *Job) interrupt() {
	job.mu.Lock()
	cancel := job.cancel
	job.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// offered records that the job read a playlist and waits to be
// confirmed.
func (job *Job) offered(p progress.Playlist) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.out = Outcome{Offer: &p}
	job.add(job.stateFor(progress.Report{Phase: progress.Offered, Playlist: p}, nil))
	close(job.settled)
}

// resume makes a confirmed job's Wait wait for it again.
func (job *Job) resume() {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.out = Outcome{}
	job.settled = make(chan struct{})
}

// tell records a phase the job entered, while it runs.
func (job *Job) tell(r progress.Report) {
	job.mu.Lock()
	defer job.mu.Unlock()
	last := job.states[len(job.states)-1]
	if last.Phase.Ended() {
		return
	}
	if r.Playlist == (progress.Playlist{}) {
		r.Playlist = last.Playlist
	}
	if r.Tally == (progress.Tally{}) {
		r.Tally = last.Tally
	}
	job.add(job.stateFor(r, nil))
}

// end records how the job ended.
func (job *Job) end(p progress.Phase, out Outcome, err error) {
	job.mu.Lock()
	last := job.states[len(job.states)-1].Report
	last.Phase = p
	job.out, job.err = out, err
	var failure error
	if p == progress.Failed {
		failure = err
	}
	job.add(job.stateFor(last, failure))
	select {
	case <-job.settled:
	default:
		close(job.settled)
	}
	job.mu.Unlock()
	close(job.done)
}

// add adds s to the job's states and wakes its followers and Watchers.
func (job *Job) add(s State) {
	job.states = append(job.states, s)
	close(job.more)
	job.more = make(chan struct{})
	job.jobs.publish(s)
}

func (job *Job) stateFor(r progress.Report, err error) State {
	return State{ID: job.id, Owner: job.owner, Link: job.link, Kind: job.kind, Report: r, Err: err}
}
