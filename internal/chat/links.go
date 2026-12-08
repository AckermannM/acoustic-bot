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
	"github.com/AckermannM/acoustic-bot/internal/instance"
)

// Links turns links into Streams; *streams.Streamer is one.
type Links interface {
	// Resolve returns the Streams link stands for, as user asks for them:
	// one, or a playlist's first items. Its errors are fit to show user.
	Resolve(ctx context.Context, link string, user int64) ([]instance.Track, error)
}

// DefaultLinkWait is how long a link command waits for its answer before
// it says that the answer comes later.
const DefaultLinkWait = 5 * time.Second

// linkTimeout bounds playing one link, waiting for an Egress and the
// download included.
const linkTimeout = 15 * time.Minute

// links returns the commands that play links as Streams (PRD 4.5). They
// need Stream from links, to go through an Egress, and playback control,
// since they start playback ([Fold Queue permissions into Control]).
func (r *Router) links() []Command {
	needs := []access.Permission{access.StreamFromLinks, access.PlaybackControl}
	return []Command{
		{Name: "ytstream", Args: "<link>", Summary: "play a link now as a Stream, without adding it to the Library; a playlist's items are queued next",
			NeedsAll: needs, Run: func(c Call) string { return r.streamLink(c, true) }},
		{Name: "qytstream", Args: "<link>", Summary: "add a link, or a playlist's items, to the Queue as Streams",
			NeedsAll: needs, Run: func(c Call) string { return r.streamLink(c, false) }},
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
// Queue. A link that takes longer than LinkWait to look up is answered
// once it plays, with Later.
func (r *Router) streamLink(c Call, now bool) string {
	link := linkArg(c.Args)
	if link == "" {
		name := "qytstream"
		if now {
			name = "ytstream"
		}
		return fmt.Sprintf("Send %s%s <link>, such as a YouTube link.", c.Prefix(), name)
	}
	if c.User == nil {
		return sentence(egress.ErrNotAUser) + fmt.Sprintf(" Send %slink with a code from the web UI.", c.Prefix())
	}
	if r.o.Player.Status(c.Instance.ID).State != instance.Connected {
		return notConnectedReply
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Ctx), linkTimeout)
	answer := make(chan string, 1)
	go func() {
		defer cancel()
		answer <- r.playLink(ctx, c, link, now)
	}()
	if r.o.Later == nil {
		return <-answer
	}
	select {
	case a := <-answer:
		return a
	case <-time.After(r.o.LinkWait):
	}
	go func() {
		a := <-answer
		lctx, lcancel := context.WithTimeout(context.WithoutCancel(c.Ctx), chatLaterTimeout)
		defer lcancel()
		r.o.Later(lctx, c.Instance.ID, c.Message, a)
	}()
	return "Fetching " + link + " …"
}

// chatLaterTimeout bounds sending a later answer.
const chatLaterTimeout = 10 * time.Second

// playLink looks link up for the sender of c and plays it, and returns
// the answer.
func (r *Router) playLink(ctx context.Context, c Call, link string, now bool) string {
	tracks, err := r.o.Links.Resolve(ctx, link, c.User.ID)
	if err != nil {
		r.log.Info("chat: a link didn't play", "url", link, "err", err)
		return "Can't play that link: " + strings.TrimSuffix(err.Error(), ".") + "."
	}
	id, by := c.Instance.ID, adder(c)
	first, rest := tracks[0], tracks[1:]
	pos := 0
	if now {
		if err := r.o.Player.Play(id, first); err != nil {
			return r.playerError("play a Stream", err)
		}
		// The playlist's other items come next, in order.
		for i := len(rest) - 1; i >= 0; i-- {
			if _, err := r.o.Player.Enqueue(id, instance.QueueItem{Track: rest[i], Adder: by}, true); err != nil {
				return r.playerError("queue a Stream", err)
			}
		}
	} else {
		for i, t := range tracks {
			p, err := r.o.Player.Enqueue(id, instance.QueueItem{Track: t, Adder: by}, false)
			if err != nil {
				return r.playerError("queue a Stream", err)
			}
			if i == 0 {
				pos = p
			}
		}
	}
	switch {
	case len(rest) == 0 && pos == 0:
		return "Playing " + first.Name() + " now."
	case len(rest) == 0:
		return fmt.Sprintf("Queued %s at position %d.", first.Name(), pos)
	case pos == 0:
		return fmt.Sprintf("Playing %s now; %d more from the playlist are next in the Queue.", first.Name(), len(rest))
	}
	return fmt.Sprintf("Queued %d Streams from the playlist, from position %d.", len(tracks), pos)
}

// sentence writes err's text as a sentence.
func sentence(err error) string {
	s := strings.TrimSuffix(err.Error(), ".")
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:] + "."
}
