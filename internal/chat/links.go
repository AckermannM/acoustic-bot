package chat

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/progress"
)

// DefaultLinkWait is how long a link command waits for its answer before
// it says why it is slow.
const DefaultLinkWait = 5 * time.Second

// linkTimeout bounds playing one link, waiting for an Egress and the
// download included.
const linkTimeout = 15 * time.Minute

// links returns the commands that play links as Streams (PRD 4.5). They
// need Stream from links, to go through an Egress, and playback control,
// since they start playback ([Fold Queue permissions into Control]).
func (r *Router) links() []Command {
	needs := []access.Permission{access.StreamFromLinks, access.PlaybackControl}
	switches := []feature.ID{feature.Streaming}
	return []Command{
		{Name: "ytstream", Args: "<link>", Summary: "play a link now as a Stream, without adding it to the Library; a playlist's items are queued next",
			NeedsAll: needs, When: switches, Run: func(c Call) string { return r.streamLink(c, true) }},
		{Name: "qytstream", Args: "<link>", Summary: "add a link, or a playlist's items, to the Queue as Streams",
			NeedsAll: needs, When: switches, Run: func(c Call) string { return r.streamLink(c, false) }},
	}
}

// urlMarkup is how TeamSpeak marks links in chat: [URL]link[/URL], or
// [URL=link]text[/URL].
var urlMarkup = regexp.MustCompile(`(?i)^\[url(?:=([^\]]+))?\](.*)\[/url\]$`)

// linkArg is the link a link command was sent, without TeamSpeak's
// markup.
func linkArg(args string) string {
	if m := urlMarkup.FindStringSubmatch(args); m != nil {
		if m[1] != "" {
			return strings.TrimSpace(m[1])
		}
		return strings.TrimSpace(m[2])
	}
	return args
}

// streamLink plays the link c names as a Stream now, or adds it to the
// Queue.
func (r *Router) streamLink(c Call, now bool) string {
	name := "qytstream"
	if now {
		name = "ytstream"
	}
	return r.linkCommand(c, name, linkTimeout, func(ctx context.Context, link string) *linkjobs.Job {
		return r.o.Jobs.Stream(ctx, link, c.User.ID, linkjobs.TakePlaylists)
	}, func(ctx context.Context, job *linkjobs.Job) string {
		return r.playLink(ctx, c, job, now)
	})
}

// linkCommand runs a link command, named name, for the link c names, as
// a Link job that start starts on a context of its own, which ends after
// timeout, or never if 0; answer waits for the job and returns the
// answer. Only Users can start yt-dlp jobs.
//
// A command whose answer takes longer than LinkWait says why it is slow
// instead, and then, with Later, says it once for each slow phase the
// job enters and gives the answer once there is one. One that answers in
// time says nothing else, so that the channel stays quiet.
func (r *Router) linkCommand(c Call, name string, timeout time.Duration,
	start func(ctx context.Context, link string) *linkjobs.Job, answer func(ctx context.Context, job *linkjobs.Job) string) string {
	link := linkArg(c.Args)
	if link == "" {
		return fmt.Sprintf("Send %s%s <link>, such as a YouTube link.", c.Prefix(), name)
	}
	if c.User == nil {
		return sentence(egress.ErrNotAUser) + fmt.Sprintf(" Send %slink with a code from the web UI.", c.Prefix())
	}
	if r.o.Player.Status(c.Instance.ID).State != instance.Connected {
		return notConnectedReply
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(c.Ctx))
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(context.WithoutCancel(c.Ctx), timeout)
	}
	job := start(ctx, link)
	answered := make(chan string, 1)
	go func() {
		defer cancel()
		answered <- answer(ctx, job)
	}()
	if r.o.Later == nil {
		return <-answered
	}
	select {
	case a := <-answered:
		return a
	case <-time.After(r.o.LinkWait):
	}
	states, more := job.Since(0)
	reply := ""
	// Reading a link without knowing more is said only now: later, it
	// comes right before the playlist's name or the item fetched.
	said := map[lineKind]bool{readingLine: true}
	if kind, line := slowLine(states[len(states)-1], link); line != "" {
		said[kind], reply = true, line
	}
	go r.tellSlow(c, job, link, len(states), more, said, answered)
	return reply
}

// tellSlow says, with Later, why job is slow each time it enters a slow
// phase it hasn't said yet, from its from-th state on, until there is an
// answer; then the answer. said are the kinds of lines said already.
func (r *Router) tellSlow(c Call, job *linkjobs.Job, link string, from int, more <-chan struct{}, said map[lineKind]bool, answered <-chan string) {
	tell := func(text string) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Ctx), chatLaterTimeout)
		defer cancel()
		r.o.Later(ctx, c.Instance.ID, c.Message, text)
	}
	// sayNew says the lines of the states since from not said yet.
	sayNew := func() {
		var states []linkjobs.State
		states, more = job.Since(from)
		from += len(states)
		for _, s := range states {
			if kind, line := slowLine(s, link); line != "" && !said[kind] {
				said[kind] = true
				tell(line)
			}
		}
	}
	for {
		select {
		case a := <-answered:
			// The phases the job went through before it answered come
			// first, in order.
			sayNew()
			tell(a)
			return
		case <-more:
			sayNew()
		}
	}
}

// lineKind is a kind of slow line: its phase, and which part of it, so
// that each is said once.
type lineKind struct {
	phase progress.Phase
	// part is 1 for a playlist read, and a save's quarter.
	part int
}

// readingLine is the kind of line that says a link is read, before more
// is known.
var readingLine = lineKind{phase: progress.Reading}

// slowLine says why a job in state s, for link, is slow, and which kind
// of line that is: "" for a state that isn't slow.
func slowLine(s linkjobs.State, link string) (kind lineKind, line string) {
	kind = lineKind{phase: s.Phase}
	switch s.Phase {
	case progress.WaitingForEgress:
		egress := "your Egress"
		if s.Egress != "" {
			egress += " " + s.Egress
		}
		return kind, fmt.Sprintf("Waiting for %s to come online (up to %s) …", egress, minutes(s.Wait))
	case progress.Reading:
		if s.Name != "" {
			kind.part = 1
			return kind, fmt.Sprintf("Reading playlist %s (%d %s) …", s.Name, s.Items, plural(s.Items, "item", "items"))
		}
		return kind, "Reading " + link + " …"
	case progress.Fetching:
		return kind, "Fetching " + s.Item + " …"
	case progress.Saving:
		// At most one line each quarter of a playlist save; its end is
		// the answer.
		done := s.Saved + s.Failed
		if s.Total == 0 || done == s.Total {
			return kind, ""
		}
		if kind.part = done * 4 / s.Total; kind.part > 0 {
			return kind, fmt.Sprintf("Saving %s: %d of %d …", s.Name, done, s.Total)
		}
	}
	return kind, ""
}

// minutes writes d in whole minutes, at least one.
func minutes(d time.Duration) string {
	return fmt.Sprintf("%d min", max(1, int(d.Round(time.Minute)/time.Minute)))
}

// chatLaterTimeout bounds sending a later message.
const chatLaterTimeout = 10 * time.Second

// playLink waits for job to turn its link into Streams for the sender of
// c and plays them, and returns the answer.
func (r *Router) playLink(ctx context.Context, c Call, job *linkjobs.Job, now bool) string {
	out, err := job.Wait(ctx)
	if err != nil {
		r.log.Info("chat: a link didn't play", "url", job.Link(), "err", err)
		return "Can't play that link: " + strings.TrimSuffix(err.Error(), ".") + "."
	}
	tracks := out.Tracks
	// Streaming may have been switched off, and the Queues emptied of
	// Streams, while the link was looked up.
	if off, err := r.off(ctx, feature.Streaming); err != nil {
		r.log.Error("chat: read Feature switch", "instance", c.Instance.ID, "err", err)
		return internalErrorReply
	} else if off != nil {
		return r.o.Forced.Reason(off.ID)
	}
	pos, refused := r.playTracks(c, tracks, now, "a Stream")
	if refused != "" {
		return refused
	}
	first, rest := tracks[0], tracks[1:]
	switch {
	case len(rest) == 0 && pos == 0:
		return "Playing " + first.Name() + " now." + wholePlaylistNote(c, out.List, "qytstream")
	case len(rest) == 0:
		return fmt.Sprintf("Queued %s at position %d.", first.Name(), pos) + wholePlaylistNote(c, out.List, "qytstream")
	case pos == 0:
		return fmt.Sprintf("Playing %s now; %d more from the playlist are next in the Queue.", first.Name(), len(rest))
	}
	return fmt.Sprintf("Queued %d Streams from the playlist, from position %d.", len(tracks), pos)
}

// playTracks plays tracks for the sender of c: the first now and the
// others next, in order, or all at the end of the Queue. It returns the
// first's Queue position (0 if it plays now), or the answer if the
// Instance refused; what names them in that answer.
func (r *Router) playTracks(c Call, tracks []instance.Track, now bool, what string) (int, string) {
	id, by := c.Instance.ID, adder(c)
	if now {
		if err := r.o.Player.Play(id, tracks[0]); err != nil {
			return 0, r.playerError("play "+what, err)
		}
		rest := tracks[1:]
		for i := len(rest) - 1; i >= 0; i-- {
			if _, err := r.o.Player.Enqueue(id, instance.QueueItem{Track: rest[i], Adder: by}, true); err != nil {
				return 0, r.playerError("queue "+what, err)
			}
		}
		return 0, ""
	}
	pos := 0
	for i, t := range tracks {
		p, err := r.o.Player.Enqueue(id, instance.QueueItem{Track: t, Adder: by}, false)
		if err != nil {
			return 0, r.playerError("queue "+what, err)
		}
		if i == 0 {
			pos = p
		}
	}
	return pos, ""
}

// sentence writes err's text as a sentence.
func sentence(err error) string {
	s := strings.TrimSuffix(err.Error(), ".")
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:] + "."
}
