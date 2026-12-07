package chat

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// Player is what the playback commands need from the Instances.
type Player interface {
	Play(id int64, t instance.Track) error
	Stop(id int64) error
	Next(id int64) error
	Enqueue(id int64, it instance.QueueItem, front bool) (int, error)
	SetVolume(id int64, percent int)
	Status(id int64) instance.Status
}

// queueListMax is how many Queue items !queue lists.
const queueListMax = 10

// playback returns the playback commands, with SinusBot's names and
// aliases (PRD 4.6).
func (r *Router) playback() []Command {
	return []Command{
		{Name: "play", Aliases: []string{"p"}, Args: "<track>", Summary: "play a Track now, by name or #ID",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.play},
		{Name: "queue", Aliases: []string{"q"}, Args: "[<track>]", Summary: "add a Track to the Queue, or list the Queue",
			Needs: []access.Permission{access.QueueAdd}, Run: func(c Call) string { return r.enqueue(c, false) }},
		{Name: "queuenext", Args: "<track>", Summary: "add a Track to the front of the Queue",
			Needs: []access.Permission{access.QueueAddFront}, Run: func(c Call) string { return r.enqueue(c, true) }},
		{Name: "next", Summary: "skip to the next item in the Queue",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.next},
		{Name: "stop", Summary: "stop playing; the Queue stays",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.stop},
		{Name: "vol", Args: "[0-100]", Summary: "show or set the volume",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.volume},
		{Name: "playing", Summary: "show what is playing", Run: r.playing},
	}
}

const notConnectedReply = "This Instance isn't connected."

// track finds the Track c's arguments name: "#12" or "12" by ID, anything
// else by title, artist or album. It returns the answer to send instead
// when there is none.
func (r *Router) track(c Call) (instance.Track, string) {
	if c.Args == "" {
		return instance.Track{}, "Name a Track by its title, artist or album, or by #ID."
	}
	var t store.Track
	var err error
	if id, perr := strconv.ParseInt(strings.TrimPrefix(c.Args, "#"), 10, 64); perr == nil {
		t, err = r.o.Store.Track(c.Ctx, id)
	} else {
		var found []store.Track
		found, err = r.o.Store.SearchTracks(c.Ctx, c.Args, 1)
		if err == nil && len(found) == 0 {
			err = store.ErrNotFound
		}
		if err == nil {
			t = found[0]
		}
	}
	if errors.Is(err, store.ErrNotFound) {
		return instance.Track{}, fmt.Sprintf("No Track matches %q.", c.Args)
	}
	if err != nil {
		r.log.Error("chat: find Track", "err", err)
		return instance.Track{}, internalErrorReply
	}
	path, err := r.o.TrackPath(t.Blob)
	if err != nil {
		r.log.Error("chat: find the Track's audio", "track", t.ID, "err", err)
		return instance.Track{}, internalErrorReply
	}
	return instance.NewTrack(t, path), ""
}

func (r *Router) play(c Call) string {
	t, reply := r.track(c)
	if reply != "" {
		return reply
	}
	if err := r.o.Player.Play(c.Instance.ID, t); err != nil {
		return r.playerError("play", err)
	}
	return "Playing " + t.Name() + "."
}

// enqueue adds the named Track to the Queue, or lists the Queue when none
// is named and it goes to the end.
func (r *Router) enqueue(c Call, front bool) string {
	if c.Args == "" && !front {
		return r.listQueue(c)
	}
	t, reply := r.track(c)
	if reply != "" {
		return reply
	}
	it := instance.QueueItem{Track: t, By: c.Message.From.Nickname}
	if c.User != nil {
		it.AddedBy, it.By = c.User.ID, c.User.Username
	}
	pos, err := r.o.Player.Enqueue(c.Instance.ID, it, front)
	if err != nil {
		return r.playerError("queue", err)
	}
	if pos == 0 {
		return "Playing " + t.Name() + " now."
	}
	return fmt.Sprintf("Queued %s at position %d.", t.Name(), pos)
}

func (r *Router) listQueue(c Call) string {
	q := r.o.Player.Status(c.Instance.ID).Queue
	if len(q) == 0 {
		return "The Queue is empty."
	}
	var b strings.Builder
	b.WriteString("Queue:")
	for i, it := range q[:min(len(q), queueListMax)] {
		fmt.Fprintf(&b, "\n%d. %s (added by %s)", i+1, it.Track.Name(), it.By)
	}
	if len(q) > queueListMax {
		fmt.Fprintf(&b, "\n… and %d more.", len(q)-queueListMax)
	}
	return b.String()
}

func (r *Router) next(c Call) string {
	if err := r.o.Player.Next(c.Instance.ID); err != nil {
		return r.playerError("skip", err)
	}
	if p := r.o.Player.Status(c.Instance.ID).Playing; p != nil {
		return "Skipped. Now playing " + p.Name() + "."
	}
	return "Skipped. The Queue is empty."
}

func (r *Router) stop(c Call) string {
	if err := r.o.Player.Stop(c.Instance.ID); err != nil {
		return r.playerError("stop", err)
	}
	return "Stopped."
}

func (r *Router) volume(c Call) string {
	if c.Args == "" {
		return fmt.Sprintf("The volume is %d %%.", c.Instance.Volume)
	}
	v, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(c.Args), "%"))
	if err != nil || v < 0 || v > 100 {
		return "The volume is 0 to 100."
	}
	if err := r.o.Store.SetInstanceVolume(c.Ctx, c.Instance.ID, v); err != nil {
		r.log.Error("chat: set volume", "err", err)
		return internalErrorReply
	}
	r.o.Player.SetVolume(c.Instance.ID, v)
	return fmt.Sprintf("Volume set to %d %%.", v)
}

func (r *Router) playing(c Call) string {
	st := r.o.Player.Status(c.Instance.ID)
	msg := "Nothing is playing."
	if st.Playing != nil {
		msg = "Now playing: " + st.Playing.Name() + "."
	}
	if n := len(st.Queue); n > 0 {
		msg += fmt.Sprintf(" %d in the Queue.", n)
	}
	return msg
}

func (r *Router) playerError(what string, err error) string {
	if errors.Is(err, instance.ErrNotConnected) {
		return notConnectedReply
	}
	r.log.Error("chat: "+what, "err", err)
	return internalErrorReply
}
