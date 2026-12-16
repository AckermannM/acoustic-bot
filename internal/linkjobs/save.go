package linkjobs

// Saving playlists
//
// A playlist save runs in the background, on the job's own context: once
// it began, its Library Playlist exists, and its items wait in the Queue
// as pending items (Place). It downloads them one at a time, from its
// download line, which starts in playlist order; each becomes its Track
// in the Queue (Queue.Saved) and joins the Playlist once saved, so the
// first plays without waiting for the rest. An item that fails leaves the
// Queue (Queue.Unpend). Cancel, or downloading links going off (StopSaves,
// or the Downloader refusing with downloads.ErrOff), stops the save at
// once, yt-dlp and all: what was saved stays, the remaining pending items
// leave the Queue. A save stopped by the switch ends done, not cancelled,
// with its Tally's Off set, so that its requester is told why.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/progress"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// Why a pending item has no audio.
var (
	// ErrSaveEnded is a pending item whose save ended or is unknown.
	ErrSaveEnded = errors.New("that item's playlist save has ended")
	// errNotSaved is an item a save stopped before.
	errNotSaved = errors.New("the playlist save stopped before this item")
)

// SavingError refuses a playlist save to a User whose other playlist save
// runs. Its text is fit to show them.
type SavingError struct {
	// Job is the save that runs, and Playlist its name; Done of Total
	// items are saved or failed so far.
	Job         int64
	Playlist    string
	Done, Total int
}

func (e *SavingError) Error() string {
	return fmt.Sprintf("you're already saving %s (%d of %d); cancel it or wait", e.Playlist, e.Done, e.Total)
}

// savingLocked returns why user may not start a playlist save now: their other
// save that runs; nil if none does. j.mu must be held.
func (j *Jobs) savingLocked(user int64) error {
	for id, s := range j.saves {
		if s.owner != user || !s.running() {
			continue
		}
		st := s.job.State()
		total := st.Total
		if total == 0 {
			total = len(s.entries)
		}
		return &SavingError{Job: id, Playlist: s.name, Done: st.Saved + st.Failed, Total: total}
	}
	return nil
}

// save is a playlist save under way: its items and its download line.
type save struct {
	// job is the save's job, owner its User; name and entries are its
	// playlist's.
	job     *Job
	owner   int64
	name    string
	entries []downloads.Entry

	mu sync.Mutex
	// line is the items still to download, in the order they will be:
	// playlist order to begin with.
	line []*item
	// byLink is the first item from each link.
	byLink map[string]*item
	// current is the item that downloads now, nil between items.
	current *item
	// stopped is set once downloading links went off.
	stopped bool
	// ended is when the save ended; zero while it runs.
	ended time.Time
}

func newSave(job *Job, owner int64, l *downloads.Listing) *save {
	s := &save{job: job, owner: owner, name: l.Name, entries: l.Entries, byLink: map[string]*item{}}
	for i, e := range l.Entries {
		it := &item{i: i, entry: e, done: make(chan struct{}), listeners: map[int]func(progress.Report){}}
		s.line = append(s.line, it)
		if s.byLink[e.Link] == nil {
			s.byLink[e.Link] = it
		}
	}
	return s
}

// next takes the item to download next off the line; nil once the line
// is empty or the save stopped.
func (s *save) next() *item {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = nil
	if s.stopped || len(s.line) == 0 {
		return nil
	}
	s.current, s.line = s.line[0], s.line[1:]
	return s.current
}

// ahead moves it, if it still waits in the line, to the front, behind
// the items that play already if it doesn't play itself; and records that
// it plays if plays.
func (s *save) ahead(it *item, plays bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if plays {
		it.awaited++
	}
	i := slices.Index(s.line, it)
	if i < 0 {
		return
	}
	to := 0
	if !plays {
		for to < i && s.line[to].awaited > 0 {
			to++
		}
	}
	s.line = slices.Insert(slices.Delete(s.line, i, i+1), to, it)
}

// unawait records that it no longer plays, as ahead recorded.
func (s *save) unawait(it *item) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it.awaited--
}

// find returns the save's item from link; nil if none.
func (s *save) find(link string) *item {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byLink[link]
}

// running reports whether the save hasn't ended.
func (s *save) running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended.IsZero()
}

// stop records that downloading links went off: the save starts no
// more items.
func (s *save) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
}

// isStopped reports whether stop was called.
func (s *save) isStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}

// drain ends the items still in the line, unsaved, and returns how many
// there were.
func (s *save) drain(at time.Time) int {
	s.mu.Lock()
	rest := s.line
	s.line, s.ended = nil, at
	s.mu.Unlock()
	for _, it := range rest {
		it.finish(instance.Track{}, errNotSaved)
	}
	return len(rest)
}

func (s *save) endedBefore(t time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.ended.IsZero() && s.ended.Before(t)
}

// item is one item of a playlist save.
type item struct {
	i     int
	entry downloads.Entry
	// done closes once the item is saved, failed or not started.
	done  chan struct{}
	track instance.Track
	err   error
	// awaited is how many Instances wait for it to play it; guarded by
	// its save's mu.
	awaited int

	mu sync.Mutex
	// last is the latest Report of its download, nil before it starts.
	last      *progress.Report
	listeners map[int]func(progress.Report)
	nextL     int
}

// tell hears a Report of the item's download and passes it on to whoever
// waits for the item.
func (it *item) tell(r progress.Report) {
	it.mu.Lock()
	it.last = &r
	ls := make([]func(progress.Report), 0, len(it.listeners))
	for _, l := range it.listeners {
		ls = append(ls, l)
	}
	it.mu.Unlock()
	for _, l := range ls {
		l(r)
	}
}

// listen tells l the item's Reports, from the latest on, until stop is
// called. An item that waits in the line downloads as far as l can tell.
func (it *item) listen(l func(progress.Report)) (stop func()) {
	it.mu.Lock()
	id := it.nextL
	it.nextL++
	it.listeners[id] = l
	last := it.last
	it.mu.Unlock()
	if last != nil {
		l(*last)
	} else {
		l(progress.Report{Phase: progress.Fetching, Item: it.entry.Title})
	}
	return func() {
		it.mu.Lock()
		delete(it.listeners, id)
		it.mu.Unlock()
	}
}

func (it *item) finish(t instance.Track, err error) {
	it.track, it.err = t, err
	close(it.done)
}

// savePlaylist saves the playlist l for user as job, in the background
// as Saving playlists says, queueing none of the items p skips, and returns what it saved once it ended. It
// fails only if the save couldn't begin, a SavingError if another save
// of user's runs; a cancelled save gives what it saved, with
// context.Canceled, and one stopped by downloading links going off what
// it saved, with no error.
func (j *Jobs) savePlaylist(ctx context.Context, job *Job, l *downloads.Listing, user int64, p Playlists, place Place) (Outcome, error) {
	s := newSave(job, user, l)
	j.mu.Lock()
	if err := j.savingLocked(user); err != nil {
		j.mu.Unlock()
		return Outcome{}, err
	}
	j.saves[job.id] = s
	j.mu.Unlock()
	ps, err := j.o.Saves.BeginPlaylist(ctx, l, user)
	if err != nil {
		j.mu.Lock()
		delete(j.saves, job.id)
		j.mu.Unlock()
		return Outcome{}, err
	}

	playlist := ps.Playlist
	res := downloads.Result{Playlist: &playlist}
	out := Outcome{}
	if place != nil {
		pending := make([]instance.Track, 0, len(l.Entries))
		for _, e := range l.Entries {
			if !p.skips(e.Link) {
				pending = append(pending, instance.Track{Pending: job.id, URL: e.Link, Title: e.Title, Artist: e.Artist, Duration: e.Duration, Requester: user})
			}
		}
		if err := place(pending); err != nil {
			j.o.Log.Warn("a playlist save's items weren't queued", "job", job.id, "err", err)
		} else {
			out.Queued = true
		}
	}
	total := len(l.Entries)
	tell := func() {
		progress.Tell(ctx, progress.Report{Phase: progress.Saving, Playlist: l.Playlist,
			Tally: progress.Tally{Saved: len(res.Tracks), Failed: res.Failed, Stopped: res.Stopped, Total: total, Off: s.isStopped()}})
	}
	tell()
	for ctx.Err() == nil {
		it := s.next()
		if it == nil {
			break
		}
		// The item's download tells whoever waits for it; the job hears
		// only that it waits for an Egress, and then that it saves on.
		ictx := progress.With(ctx, func(r progress.Report) {
			it.tell(r)
			switch r.Phase {
			case progress.WaitingForEgress:
				progress.Tell(ctx, r)
			case progress.Fetching:
				if job.State().Phase == progress.WaitingForEgress {
					tell()
				}
			}
		})
		t, added, err := j.o.Saves.SaveItem(ictx, ps, it.i)
		var pt instance.Track
		if err == nil {
			pt, err = j.playable(t)
		}
		switch {
		case err == nil:
			res.Tracks = append(res.Tracks, t)
			if added {
				res.Added++
			}
			if j.o.Queue != nil {
				j.o.Queue.Saved(job.id, it.entry.Link, pt)
			}
			it.finish(pt, nil)
		case errors.Is(err, downloads.ErrOff) || s.isStopped():
			res.Stopped++
			s.stop()
			it.finish(instance.Track{}, errNotSaved)
		case ctx.Err() != nil:
			it.finish(instance.Track{}, ctx.Err())
		default:
			j.o.Log.Info("a playlist item wasn't saved", "job", job.id, "url", it.entry.Link, "err", err)
			res.Failed++
			if j.o.Queue != nil {
				j.o.Queue.Unpend(job.id, it.entry.Link)
			}
			it.finish(instance.Track{}, err)
		}
		tell()
	}
	rest := s.drain(j.o.Now())
	if j.o.Queue != nil {
		j.o.Queue.ForgetPending(job.id, "")
	}
	out.Saved = res
	if s.isStopped() {
		out.Saved.Stopped += rest
		res.Stopped += rest
		tell()
		return out, nil
	}
	return out, ctx.Err()
}

// playable is the saved Track t as Instances play it.
func (j *Jobs) playable(t store.Track) (instance.Track, error) {
	if j.o.Playable == nil {
		return instance.NewTrack(t, ""), nil
	}
	return j.o.Playable(t)
}

// AwaitPending waits until the pending item t of a playlist save is
// saved, and returns the Track it became, as Instances play it; or why it
// wasn't. Meanwhile it tells ctx's listener (package progress) that the
// item downloads, or waits for an Egress. It is instance.Options'
// AwaitPending: an Instance calls it when the item comes up to play.
func (j *Jobs) AwaitPending(ctx context.Context, t instance.Track) (instance.Track, error) {
	if j == nil {
		return instance.Track{}, ErrSaveEnded
	}
	j.mu.Lock()
	s := j.saves[t.Pending]
	j.mu.Unlock()
	if s == nil {
		return instance.Track{}, ErrSaveEnded
	}
	it := s.find(t.URL)
	if it == nil {
		return instance.Track{}, ErrSaveEnded
	}
	s.ahead(it, true)
	defer s.unawait(it)
	stop := it.listen(func(r progress.Report) { progress.Tell(ctx, r) })
	defer stop()
	select {
	case <-it.done:
		return it.track, it.err
	case <-ctx.Done():
		return instance.Track{}, ctx.Err()
	}
}

// Upcoming moves the pending item t, which comes up next in an
// Instance's Queue, ahead in its save's line, behind only the items that
// play: so that it is likely saved by the time it plays. It is for
// instance.Options.Upcoming, and ignores anything but pending items.
func (j *Jobs) Upcoming(t instance.Track) {
	if j == nil || t.Pending == 0 {
		return
	}
	j.mu.Lock()
	s := j.saves[t.Pending]
	j.mu.Unlock()
	if s == nil {
		return
	}
	if it := s.find(t.URL); it != nil {
		s.ahead(it, false)
	}
}

// StopSaves stops every playlist save, as downloading links was switched
// off, the way Cancel does: yt-dlp stops, its Route is released, and the
// save's pending items leave the Queue at once. Each save ends done, with
// its Tally saying downloading links went off.
func (j *Jobs) StopSaves() {
	if j == nil {
		return
	}
	j.mu.Lock()
	var running []*save
	for _, s := range j.saves {
		if s.running() {
			running = append(running, s)
		}
	}
	j.mu.Unlock()
	for _, s := range running {
		s.stop()
		if j.o.Queue != nil {
			j.o.Queue.ForgetPending(s.job.id, "")
		}
		s.job.interrupt()
	}
}
