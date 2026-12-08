package chat

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/fuzzy"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// Player is what the playback commands need from the Instances.
type Player interface {
	Play(id int64, t instance.Track) error
	Stop(id int64) error
	Next(id int64) error
	Previous(id int64, by instance.Adder) error
	Pause(id int64) error
	Resume(id int64) error
	Enqueue(id int64, it instance.QueueItem, front bool) (int, error)
	ClearQueue(id int64) (int, error)
	SetVolume(id int64, percent int)
	Status(id int64) instance.Status
	PlayPlaylist(id int64, p instance.Playlist) error
	SetRepeat(id int64, mode store.RepeatMode)
	SetShuffle(id int64, on bool)
	SeekTo(id int64, pos time.Duration) error
	SeekBy(id int64, d time.Duration) error
	Join(ctx context.Context, id int64, clientID string) error
}

// queueListMax is how many Queue items !queue lists.
const queueListMax = 10

// searchMax is how many Tracks !search lists.
const searchMax = 10

// closestMax is how many Tracks a refused weak match lists instead.
const closestMax = 3

// playback returns the playback commands, with SinusBot's names and
// aliases (PRD 4.6).
func (r *Router) playback() []Command {
	return []Command{
		{Name: "play", Aliases: []string{"p"}, Args: "[<track>]", Summary: "play a Track now, by name or #ID, or resume",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.play},
		{Name: "pause", Summary: "pause, or resume when paused",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.pause},
		{Name: "resume", Summary: "play on from where it was paused",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.resume},
		{Name: "queue", Aliases: []string{"q"}, Args: "[<track>]", Summary: "add a Track to the Queue, or list the Queue",
			Needs: []access.Permission{access.PlaybackControl}, Run: func(c Call) string { return r.enqueue(c, false) }},
		{Name: "queuenext", Args: "<track>", Summary: "add a Track to the front of the Queue",
			Needs: []access.Permission{access.PlaybackControl}, Run: func(c Call) string { return r.enqueue(c, true) }},
		{Name: "clearq", Aliases: []string{"cq"}, Summary: "clear the Queue; what plays now plays on",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.clearQueue},
		{Name: "next", Summary: "skip to the next item in the Queue",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.next},
		{Name: "prev", Aliases: []string{"previous"}, Summary: "go back to the Track before, or start this one again after its first 3 s",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.previous},
		{Name: "stop", Summary: "stop playing; the Queue stays",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.stop},
		{Name: "seek", Args: "<m:ss | h:mm:ss | seconds | +s | -s>", Summary: "jump to a position in the Track, or by seconds on or back",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.seek},
		{Name: "vol", Args: "[0-100]", Summary: "show or set the volume",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.volume},
		{Name: "playing", Summary: "show what is playing", Run: r.playing},
		{Name: "playlist", Args: "[<playlist>]", Summary: "play a Playlist, by name or #ID, or list the Playlists",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.playlist},
		{Name: "stream", Args: "[<station>]", Summary: "play a Station, by name or #ID, or list the Stations",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.stream},
		{Name: "repeat", Args: "[one|playlist|off]", Summary: "set or cycle what repeats: the Track, the Playlist or nothing",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.repeat},
		{Name: "shuffle", Args: "[on|off]", Summary: "shuffle the Playlist or play it in order; the Queue is never shuffled",
			Needs: []access.Permission{access.PlaybackControl}, Run: r.shuffle},
		{Name: "search", Args: "<words>", Summary: "find Tracks in the Library by title, artist or album",
			Needs: []access.Permission{access.LibraryView, access.PlaybackControl}, Run: r.search},
		{Name: "join", Summary: "move this Instance to your channel",
			Needs: []access.Permission{access.InstanceConnect}, Run: r.join},
	}
}

// join moves the Instance to the caller's channel.
func (r *Router) join(c Call) string {
	err := r.o.Player.Join(c.Ctx, c.Instance.ID, c.Message.From.ID)
	switch {
	case err == nil:
		return "Coming."
	case errors.Is(err, instance.ErrNotConnected):
		return notConnectedReply
	case errors.Is(err, instance.ErrNoSuchClient):
		return "The Voice server doesn't show you right now, so this Instance can't find you. Try again in a moment."
	}
	return fmt.Sprintf("This Instance couldn't join your channel: %v", err)
}

const (
	notConnectedReply   = "This Instance isn't connected."
	nothingPlayingReply = "Nothing is playing."
	nothingPausedReply  = "Nothing is paused."
)

// playerReplies are the errors with which an Instance refuses a playback
// control in the state it is in, and the reply to each.
var playerReplies = []struct {
	err   error
	reply string
}{
	{instance.ErrNotConnected, notConnectedReply},
	{instance.ErrNothingPlaying, nothingPlayingReply},
	{instance.ErrNotPaused, nothingPausedReply},
	{instance.ErrNotSeekable, "Can't seek in live audio."},
	{instance.ErrNothingBefore, "There is nothing to go back to."},
}

// track finds the Track c's arguments name: "#12" or "12" by ID, anything
// else by the best fuzzy match of its title, artist and album, if that is
// a close one (see fuzzy.Close). It returns the answer to send instead
// when there is none: for a weak match, the closest few with their IDs.
func (r *Router) track(c Call) (instance.Track, string) {
	if c.Args == "" {
		return instance.Track{}, "Name a Track by its title, artist or album, or by #ID."
	}
	var t store.Track
	var err error
	if id, perr := strconv.ParseInt(strings.TrimPrefix(c.Args, "#"), 10, 64); perr == nil {
		t, err = r.o.Store.Track(c.Ctx, id)
	} else {
		var hits store.LibraryHits
		hits, err = r.o.Store.SearchLibrary(c.Ctx, c.Args, closestMax)
		switch {
		case err != nil:
		case len(hits.Tracks) == 0:
			err = store.ErrNotFound
		case !fuzzy.Close(c.Args, hits.Tracks[0].Score):
			var b strings.Builder
			fmt.Fprintf(&b, "No close match for %q. The closest:", c.Args)
			for _, h := range hits.Tracks {
				fmt.Fprintf(&b, "\n#%d %s", h.ID, instance.NewTrack(h.Track, "").Name())
			}
			return instance.Track{}, b.String()
		default:
			t = hits.Tracks[0].Track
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

// play plays the named Track now, or resumes when none is named.
func (r *Router) play(c Call) string {
	if c.Args == "" {
		reply := r.resume(c)
		if reply == nothingPausedReply {
			reply += " To play a Track, name it by its title, artist or album, or by #ID."
		}
		return reply
	}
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
	it := instance.QueueItem{Track: t, Adder: adder(c)}
	pos, err := r.o.Player.Enqueue(c.Instance.ID, it, front)
	if err != nil {
		return r.playerError("queue", err)
	}
	if pos == 0 {
		return "Playing " + t.Name() + " now."
	}
	return fmt.Sprintf("Queued %s at position %d.", t.Name(), pos)
}

// adder is the sender as the adder of a Queue item: their User, or else
// their nickname.
func adder(c Call) instance.Adder {
	if c.User != nil {
		return instance.Adder{AddedBy: c.User.ID, By: c.User.Username}
	}
	return instance.Adder{By: c.Message.From.Nickname}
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

// clearQueue removes every Queue item and says how many.
func (r *Router) clearQueue(c Call) string {
	n, err := r.o.Player.ClearQueue(c.Instance.ID)
	if err != nil {
		return r.playerError("clear the Queue", err)
	}
	items := fmt.Sprintf("%d items", n)
	if n == 1 {
		items = "1 item"
	}
	r.record(c, activity.QueueCleared, items)
	return "Cleared " + items + " from the Queue."
}

func (r *Router) next(c Call) string {
	var skipped string
	if p := r.o.Player.Status(c.Instance.ID).Playing; p != nil {
		skipped = p.Name()
	}
	if err := r.o.Player.Next(c.Instance.ID); err != nil {
		return r.playerError("skip", err)
	}
	r.record(c, activity.QueueSkipped, skipped)
	if p := r.o.Player.Status(c.Instance.ID).Playing; p != nil {
		return "Skipped. Now playing " + p.Name() + "."
	}
	return "Skipped. The Queue is empty."
}

// previous goes back as the sender: the Track it leaves returns to the
// Queue as theirs, unless it came from the Queue.
func (r *Router) previous(c Call) string {
	if err := r.o.Player.Previous(c.Instance.ID, adder(c)); err != nil {
		return r.playerError("go back", err)
	}
	if p := r.o.Player.Status(c.Instance.ID).Playing; p != nil {
		return "Now playing: " + p.Name() + "."
	}
	return nothingPlayingReply
}

// pause pauses what plays, or resumes it when it is paused.
func (r *Router) pause(c Call) string {
	if r.o.Player.Status(c.Instance.ID).Paused {
		return r.resume(c)
	}
	if err := r.o.Player.Pause(c.Instance.ID); err != nil {
		return r.playerError("pause", err)
	}
	msg := "Paused."
	if p := r.o.Player.Status(c.Instance.ID).Playing; p != nil {
		msg = "Paused " + p.Name() + "."
	}
	return msg + fmt.Sprintf(" Send %sresume to play on.", c.Prefix())
}

// resume plays on what was paused.
func (r *Router) resume(c Call) string {
	if err := r.o.Player.Resume(c.Instance.ID); err != nil {
		return r.playerError("resume", err)
	}
	if p := r.o.Player.Status(c.Instance.ID).Playing; p != nil {
		return "Resumed " + p.Name() + "."
	}
	return "Resumed."
}

func (r *Router) stop(c Call) string {
	if err := r.o.Player.Stop(c.Instance.ID); err != nil {
		return r.playerError("stop", err)
	}
	return "Stopped."
}

// seek jumps to the position the arguments name, "1:23", "1:02:03" or
// "90" seconds, or by the seconds "+30" on or "-10" back.
func (r *Router) seek(c Call) string {
	arg := strings.TrimSpace(c.Args)
	sign := 0
	switch {
	case strings.HasPrefix(arg, "+"):
		sign, arg = 1, arg[1:]
	case strings.HasPrefix(arg, "-"):
		sign, arg = -1, arg[1:]
	}
	d, ok := parseClock(arg)
	if !ok {
		p := c.Prefix()
		return fmt.Sprintf("Send %sseek 1:23 or %sseek 1:02:03 to jump to a position, %sseek 90 for seconds, or %sseek +30 or %sseek -10 to skip on or back.", p, p, p, p, p)
	}
	var err error
	if sign == 0 {
		err = r.o.Player.SeekTo(c.Instance.ID, d)
	} else {
		err = r.o.Player.SeekBy(c.Instance.ID, time.Duration(sign)*d)
	}
	if err != nil {
		return r.playerError("seek", err)
	}
	st := r.o.Player.Status(c.Instance.ID)
	if st.Playing == nil {
		return "That was past the end. The Queue is empty."
	}
	at := formatClock(time.Duration(st.Position) * time.Millisecond)
	if st.Paused {
		return fmt.Sprintf("Paused %s at %s. Send %sresume to play on.", st.Playing.Name(), at, c.Prefix())
	}
	return fmt.Sprintf("Playing %s from %s.", st.Playing.Name(), at)
}

// parseClock parses "90" seconds, "1:23" or "1:02:03".
func parseClock(s string) (time.Duration, bool) {
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return 0, false
	}
	var d time.Duration
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p[0] == '+' || (i > 0 && (n > 59 || len(p) > 2)) {
			return 0, false
		}
		d = d*60 + time.Duration(n)
		if d > maxSeek {
			return 0, false
		}
	}
	return d * time.Second, true
}

// maxSeek is the most seconds !seek takes, far past any Track's end.
const maxSeek = 1000 * 3600

// formatClock writes d as "1:23", or "1:02:03" from an hour on.
func formatClock(d time.Duration) string {
	s := int(d / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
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
	msg := nothingPlayingReply
	switch {
	case st.Playing != nil && st.Paused:
		msg = "Paused: " + st.Playing.Name() + "."
	case st.Playing != nil:
		msg = "Now playing: " + st.Playing.Name() + "."
	}
	if st.Playlist != nil {
		msg += fmt.Sprintf(" Playing from the Playlist %s (%d of %d).", st.Playlist.Name, st.Playlist.Position, st.Playlist.Length)
	}
	if n := len(st.Queue); n > 0 {
		msg += fmt.Sprintf(" %d in the Queue.", n)
	}
	return msg
}

// search lists the Tracks that best match the arguments fzf-style, with
// the IDs to queue them by.
func (r *Router) search(c Call) string {
	prefix := c.Prefix()
	if c.Args == "" {
		return fmt.Sprintf("Send %ssearch and words from a title, artist or album, such as %ssearch blue monday.", prefix, prefix)
	}
	hits, err := r.o.Store.SearchLibrary(c.Ctx, c.Args, searchMax)
	if err != nil {
		r.log.Error("chat: search Tracks", "err", err)
		return internalErrorReply
	}
	if len(hits.Tracks) == 0 {
		return fmt.Sprintf("No Track matches %q.", c.Args)
	}
	var b strings.Builder
	b.WriteString("Found:")
	for _, h := range hits.Tracks {
		fmt.Fprintf(&b, "\n#%d %s", h.ID, instance.NewTrack(h.Track, "").Name())
	}
	if hits.More {
		b.WriteString("\n… and more. Add words to narrow it down.")
	}
	if c.Permissions.Has(access.PlaybackControl) {
		fmt.Fprintf(&b, "\nQueue one with %sq #ID.", prefix)
	}
	return b.String()
}

// playerError is the reply to a playback control that failed with err:
// what playerReplies says for it, or else a sorry, logged as failing to do
// what.
func (r *Router) playerError(what string, err error) string {
	for _, x := range playerReplies {
		if errors.Is(err, x.err) {
			return x.reply
		}
	}
	r.log.Error("chat: "+what, "err", err)
	return internalErrorReply
}

// playlistListMax is how many Playlists !playlist lists.
const playlistListMax = 10

// playlist plays the Playlist the arguments name, "#3" or "3" by ID,
// anything else by name: an exact match first, else the first name that
// contains it. Without arguments it lists the Playlists.
func (r *Router) playlist(c Call) string {
	all, err := r.o.Store.Playlists(c.Ctx)
	if err != nil {
		r.log.Error("chat: list Playlists", "err", err)
		return internalErrorReply
	}
	if c.Args == "" {
		return listPlaylists(c, all)
	}
	var found *store.Playlist
	if id, perr := strconv.ParseInt(strings.TrimPrefix(c.Args, "#"), 10, 64); perr == nil {
		for i := range all {
			if all[i].ID == id {
				found = &all[i]
			}
		}
	} else {
		want := strings.ToLower(c.Args)
		for i := range all {
			name := strings.ToLower(all[i].Name)
			if name == want {
				found = &all[i]
				break
			}
			if found == nil && strings.Contains(name, want) {
				found = &all[i]
			}
		}
	}
	if found == nil {
		return fmt.Sprintf("No Playlist matches %q. Send %splaylist for the list.", c.Args, c.Prefix())
	}
	lib := instance.Library{Store: r.o.Store, TrackPath: r.o.TrackPath}
	p, err := lib.Playlist(c.Ctx, found.ID)
	if err != nil {
		r.log.Error("chat: load Playlist", "playlist", found.ID, "err", err)
		return internalErrorReply
	}
	err = r.o.Player.PlayPlaylist(c.Instance.ID, p)
	if errors.Is(err, instance.ErrEmptyPlaylist) {
		return fmt.Sprintf("The Playlist %s has no Tracks.", p.Name)
	}
	if err != nil {
		return r.playerError("play Playlist", err)
	}
	return fmt.Sprintf("Playing the Playlist %s, starting with %s.", p.Name, p.Tracks[0].Name())
}

// listPlaylists lists the first Playlists of all, with the IDs to play
// them by.
func listPlaylists(c Call, all []store.Playlist) string {
	if len(all) == 0 {
		return "There are no Playlists yet."
	}
	var b strings.Builder
	b.WriteString("Playlists:")
	for _, p := range all[:min(len(all), playlistListMax)] {
		n := "Tracks"
		if p.Length == 1 {
			n = "Track"
		}
		fmt.Fprintf(&b, "\n#%d %s (%d %s)", p.ID, p.Name, p.Length, n)
	}
	if len(all) > playlistListMax {
		fmt.Fprintf(&b, "\n… and %d more.", len(all)-playlistListMax)
	}
	fmt.Fprintf(&b, "\nPlay one with %splaylist #ID.", c.Prefix())
	return b.String()
}

// repeatCycle is the order !repeat alone steps through the repeat modes.
var repeatCycle = map[store.RepeatMode]store.RepeatMode{
	store.RepeatOff:      store.RepeatOne,
	store.RepeatOne:      store.RepeatPlaylist,
	store.RepeatPlaylist: store.RepeatOff,
}

// repeatReplies name each repeat mode once it is set.
var repeatReplies = map[store.RepeatMode]string{
	store.RepeatOff:      "Repeat is off.",
	store.RepeatOne:      "Repeat one: the Track loops until repeat is off or someone skips it.",
	store.RepeatPlaylist: "Repeat: the Playlist starts over when it ends.",
}

// repeat sets the repeat mode the arguments name, or cycles it: off → one
// → Playlist → off.
func (r *Router) repeat(c Call) string {
	mode := store.RepeatMode(strings.ToLower(c.Args))
	switch {
	case c.Args == "":
		mode = repeatCycle[c.Instance.Repeat]
	case !mode.Valid():
		p := c.Prefix()
		return fmt.Sprintf("Send %srepeat one, %srepeat playlist or %srepeat off, or %srepeat alone to switch.", p, p, p, p)
	}
	if err := r.o.Store.SetInstanceRepeat(c.Ctx, c.Instance.ID, mode); err != nil {
		r.log.Error("chat: set repeat", "err", err)
		return internalErrorReply
	}
	r.o.Player.SetRepeat(c.Instance.ID, mode)
	return repeatReplies[mode]
}

// shuffle turns shuffle on or off as the arguments say, or switches it.
func (r *Router) shuffle(c Call) string {
	var on bool
	switch strings.ToLower(c.Args) {
	case "":
		on = !c.Instance.Shuffle
	case "on":
		on = true
	case "off":
	default:
		return fmt.Sprintf("Send %sshuffle on or %sshuffle off, or %sshuffle alone to switch.", c.Prefix(), c.Prefix(), c.Prefix())
	}
	if err := r.o.Store.SetInstanceShuffle(c.Ctx, c.Instance.ID, on); err != nil {
		r.log.Error("chat: set shuffle", "err", err)
		return internalErrorReply
	}
	r.o.Player.SetShuffle(c.Instance.ID, on)
	if on {
		return "Shuffle is on: the Playlist plays in a random order."
	}
	return "Shuffle is off: the Playlist plays in order."
}
