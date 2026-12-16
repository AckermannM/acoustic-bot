// Package progress carries what a Link job is doing, and why it is slow,
// from deep inside the packages that do the work (the Router, the
// Streamer, the Downloader) up to the Link job, through the context. The
// packages that do the work only tell; nobody listening is fine.
package progress

import (
	"context"
	"time"
)

// Phase is what a Link job is doing.
type Phase string

// A Link job's phases. It starts in Starting and goes through the slow
// phases in this order, each only if it needs to (waiting for an Egress
// may come again for each item), and ends in Done, Failed or Cancelled.
// A job asked to offer playlists stops in Offered once it has read one,
// until it is confirmed and carries on, or cancelled.
const (
	// Starting is a job that hasn't reported anything yet.
	Starting Phase = "starting"
	// WaitingForEgress is a job waiting for one of its User's Egresses
	// to come online; Report.Egress names it.
	WaitingForEgress Phase = "waiting-for-egress"
	// Reading is a job reading what its link holds; once known, a
	// playlist's name and item count are in the Report.
	Reading Phase = "reading"
	// Fetching is a job fetching an item's audio; Report.Item names it.
	Fetching Phase = "fetching"
	// Offered is a job that read a playlist and waits to be confirmed:
	// Report.Playlist, Items and Count say what it would play or save.
	// Only package linkjobs tells it.
	Offered Phase = "offered"
	// Saving is a playlist save under way: Report.Saved of Report.Total.
	Saving Phase = "saving"

	Done      Phase = "done"
	Failed    Phase = "failed"
	Cancelled Phase = "cancelled"
)

// Ended reports whether p is one of the phases a job ends in.
func (p Phase) Ended() bool { return p == Done || p == Failed || p == Cancelled }

// Report is one phase a job entered, and what goes with it.
type Report struct {
	Phase Phase
	// Egress is the name of the Egress waited for, and Wait how long the
	// wait lasts at most (WaitingForEgress).
	Egress string
	Wait   time.Duration
	// Playlist is the playlist read, once read (Reading); its Count once
	// offered (Offered).
	Playlist
	// Item is the title of the item fetched (Fetching).
	Item string
	// Tally counts a playlist save's items (Saving).
	Tally
}

// Playlist is a playlist a job read: its name and how many items it
// has, and how many of them the job would play or save, the Host's cap
// and unplayable items left out. Skipped is how many of its items the
// job was asked to leave out, as handled already (the video a link named
// besides it); Count leaves them out too.
type Playlist struct {
	Name    string
	Items   int
	Count   int
	Skipped int
}

// Tally counts a playlist save's items: Saved of Total are saved, Failed
// couldn't be, and Stopped weren't, because downloading links was
// switched off; Off says it was.
type Tally struct {
	Saved, Total    int
	Failed, Stopped int
	Off             bool
}

type key struct{}

// With returns ctx with tell listening for Reports. tell is called on
// the goroutine that does the work, so it must not block.
func With(ctx context.Context, tell func(Report)) context.Context {
	return context.WithValue(ctx, key{}, tell)
}

// Tell reports r to whoever listens on ctx, if anyone does.
func Tell(ctx context.Context, r Report) {
	if tell, ok := ctx.Value(key{}).(func(Report)); ok {
		tell(r)
	}
}
