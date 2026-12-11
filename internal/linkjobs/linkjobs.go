// Package linkjobs runs every link request, from the web and from chat,
// to play a link as Streams or save it to the Library, as a Link job: one
// with an ID, an owner (the User who asked), a phase that says why it is
// slow, and Cancel. The Streamer and the Downloader underneath keep their
// jobs (yt-dlp, the Stream cache, the Library); they and the Router tell
// a job which phase it is in through package progress.
//
// Link jobs live in memory only, like the Queue: a job is listed while it
// runs and forgotten once it ends.
package linkjobs

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/progress"
)

// Why Cancel refuses. Their texts are fit to show the caller.
var (
	ErrNoJob    = errors.New("there is no such link job running")
	ErrNotYours = errors.New("only whoever started a link job, or an Owner, may cancel it")
)

// Streams turns links into Streams; *streams.Streamer is one.
type Streams interface {
	// Resolve returns the Streams link stands for, as user asks for them:
	// one, or a playlist's first items, the first fetched. Its errors are
	// fit to show user.
	Resolve(ctx context.Context, link string, user int64) ([]instance.Track, error)
}

// Saves saves links to the Library; *downloads.Downloader is one.
type Saves interface {
	// Download saves what link holds to the Library for user. Its errors
	// are fit to show user.
	Download(ctx context.Context, link string, user int64, perms access.Set) (downloads.Result, error)
}

// Options configures Jobs.
type Options struct {
	// Streams, if set, plays links as Streams.
	Streams Streams
	// Saves, if set, saves links to the Library.
	Saves Saves
	Log   *slog.Logger
}

// Kind is what a Link job does with its link.
type Kind string

const (
	// Stream plays a link as Streams.
	Stream Kind = "stream"
	// Save saves a link to the Library.
	Save Kind = "save"
)

// Jobs runs Link jobs and lists those that run.
type Jobs struct {
	o Options

	mu   sync.Mutex
	last int64
	jobs map[int64]*Job

	// watchers watch a User's jobs, by User.
	wmu      sync.Mutex
	watchers map[int64]map[*Watcher]bool
}

// New returns Jobs that run on o's Streams and Saves.
func New(o Options) *Jobs {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Jobs{o: o, jobs: map[int64]*Job{}, watchers: map[int64]map[*Watcher]bool{}}
}

// CanStream reports whether these Jobs play links as Streams.
func (j *Jobs) CanStream() bool { return j != nil && j.o.Streams != nil }

// CanSave reports whether these Jobs save links to the Library.
func (j *Jobs) CanSave() bool { return j != nil && j.o.Saves != nil }

// Stream starts a job that turns link into Streams for user: one, or a
// playlist's first items, the first fetched so that it can play at once.
// The job runs until it ends, ctx ends or it is cancelled.
func (j *Jobs) Stream(ctx context.Context, link string, user int64) *Job {
	return j.start(ctx, Stream, link, user, func(ctx context.Context) (Outcome, error) {
		tracks, err := j.o.Streams.Resolve(ctx, link, user)
		return Outcome{Tracks: tracks}, err
	})
}

// Save starts a job that saves what link holds to the Library for user,
// whose Permissions are perms. The job runs until it ends, ctx ends or it
// is cancelled.
func (j *Jobs) Save(ctx context.Context, link string, user int64, perms access.Set) *Job {
	return j.start(ctx, Save, link, user, func(ctx context.Context) (Outcome, error) {
		res, err := j.o.Saves.Download(ctx, link, user, perms)
		return Outcome{Saved: res}, err
	})
}

// Get returns the running job with that ID.
func (j *Jobs) Get(id int64) (*Job, bool) {
	if j == nil {
		return nil, false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	job, ok := j.jobs[id]
	return job, ok
}

// Cancel cancels the running job with that ID for the User by, who may
// if it is theirs or if they are an Owner.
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

// start lists a new job and runs it.
func (j *Jobs) start(ctx context.Context, kind Kind, link string, user int64, run func(context.Context) (Outcome, error)) *Job {
	j.mu.Lock()
	j.last++
	job := &Job{jobs: j, id: j.last, owner: user, kind: kind, link: link, done: make(chan struct{}), more: make(chan struct{})}
	j.jobs[job.id] = job
	j.mu.Unlock()
	job.states = []State{job.stateFor(progress.Report{Phase: progress.Starting}, nil)}
	j.publish(job.states[0])

	ctx, job.cancel = context.WithCancel(ctx)
	ctx = progress.With(ctx, job.tell)
	go func() {
		defer job.cancel()
		out, err := run(ctx)
		end := progress.Done
		switch {
		case errors.Is(err, context.Canceled):
			end = progress.Cancelled
		case err != nil:
			end = progress.Failed
			j.o.Log.Info("a link job failed", "job", job.id, "kind", kind, "url", link, "err", err)
		}
		j.mu.Lock()
		delete(j.jobs, job.id)
		j.mu.Unlock()
		job.end(end, out, err)
	}()
	return job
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
	jobs   *Jobs
	id     int64
	owner  int64
	kind   Kind
	link   string
	cancel context.CancelFunc
	done   chan struct{}

	mu sync.Mutex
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

// Wait waits until the job ends, or ctx does, and returns its outcome.
// A cancelled job's error is context.Canceled.
func (job *Job) Wait(ctx context.Context) (Outcome, error) {
	select {
	case <-job.done:
	case <-ctx.Done():
		return Outcome{}, ctx.Err()
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	return job.out, job.err
}

// Cancel ends the job's context: yt-dlp stops, and its Route is released.
func (job *Job) Cancel() { job.cancel() }

// tell records a phase the job entered, while it runs.
func (job *Job) tell(r progress.Report) {
	job.mu.Lock()
	defer job.mu.Unlock()
	last := job.states[len(job.states)-1]
	if last.Phase.Ended() {
		return
	}
	if r.Playlist == "" {
		r.Playlist, r.Items = last.Playlist, last.Items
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
