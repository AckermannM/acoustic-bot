package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
)

// downloadCommands returns the commands that save links to the Library
// and play them (PRD 4.5). They need Download to Library and, since they
// start playback, playback control.
func (r *Router) downloadCommands() []Command {
	needs := []access.Permission{access.DownloadToLibrary, access.PlaybackControl}
	when := []feature.ID{feature.Downloads}
	return []Command{
		{Name: "yt", Aliases: []string{"ytdl"}, Args: "<link>", Summary: "save a link, or a playlist, to the Library and play it now",
			NeedsAll: needs, When: when, Run: func(c Call) string { return r.downloadLink(c, true) }},
		{Name: "qyt", Aliases: []string{"qytdl"}, Args: "<link>", Summary: "save a link, or a playlist, to the Library and add it to the Queue",
			NeedsAll: needs, When: when, Run: func(c Call) string { return r.downloadLink(c, false) }},
	}
}

// downloadLink saves the link c names to the Library and plays it now, or
// adds it to the Queue.
func (r *Router) downloadLink(c Call, now bool) string {
	name := "qyt"
	if now {
		name = "yt"
	}
	// A playlist's items are queued as pending items once its save
	// begins, and play as each is saved.
	place := func(pending []instance.Track) error {
		if _, refused := r.playTracks(c, pending, now, "a playlist's items"); refused != "" {
			return errors.New(refused)
		}
		return nil
	}
	// A save runs on a context of its own, without a timeout, like a save
	// from the web: a long playlist takes as long as it takes, and Cancel
	// stops it.
	return r.linkCommand(c, name, 0, func(ctx context.Context, link string) *linkjobs.Job {
		return r.o.Jobs.Save(ctx, link, c.User.ID, c.Permissions, linkjobs.TakePlaylists, place)
	}, func(ctx context.Context, job *linkjobs.Job) string {
		return r.saveLink(ctx, c, job, now)
	})
}

// saveLink waits for job to save its link for the sender of c and plays
// what it saved, and returns the answer.
func (r *Router) saveLink(ctx context.Context, c Call, job *linkjobs.Job, now bool) string {
	out, err := job.Wait(ctx)
	res := out.Saved
	if errors.Is(err, downloads.ErrOff) {
		return r.o.Forced.Reason(feature.Downloads)
	}
	if out.Queued {
		return r.savedPlaylist(res, job.State().Off, err)
	}
	if saving := new(linkjobs.SavingError); errors.As(err, &saving) {
		return sentence(err)
	}
	if err != nil {
		r.log.Info("chat: a link wasn't saved", "url", job.Link(), "err", err)
		return "Can't save that link: " + strings.TrimSuffix(err.Error(), ".") + "."
	}
	tracks := make([]instance.Track, 0, len(res.Tracks))
	for _, t := range res.Tracks {
		path, err := r.o.TrackPath(t.Blob)
		if err != nil {
			return r.playerError("find a saved Track's audio", err)
		}
		tracks = append(tracks, instance.NewTrack(t, path))
	}
	if len(tracks) == 0 && (res.Failed > 0 || res.Stopped > 0) {
		return "Nothing was saved: " + strings.TrimPrefix(r.shortfall(res), ", ") + "."
	}
	if len(tracks) == 0 {
		return "That playlist has nothing new in it."
	}
	pos, refused := r.playTracks(c, tracks, now, "a saved Track")
	if refused != "" {
		return refused
	}
	if res.Playlist == nil {
		first := tracks[0].Name()
		said := "Saved " + first + " to the Library"
		if res.Added == 0 {
			said = first + " is in the Library already"
		}
		if pos == 0 {
			return said + "; playing it now." + wholePlaylistNote(c, out.List, "qyt")
		}
		return fmt.Sprintf("%s; queued it at position %d.", said, pos) + wholePlaylistNote(c, out.List, "qyt")
	}
	said := fmt.Sprintf("Saved the Playlist %s (#%d): %d new %s in the Library", res.Playlist.Name, res.Playlist.ID,
		res.Added, plural(res.Added, "Track", "Tracks"))
	said += r.shortfall(res)
	switch {
	case pos == 0 && len(tracks) == 1:
		return fmt.Sprintf("%s. Playing %s now.", said, tracks[0].Name())
	case pos == 0:
		return fmt.Sprintf("%s. Playing %s now; %d more are next in the Queue.", said, tracks[0].Name(), len(tracks)-1)
	}
	return fmt.Sprintf("%s. Queued its %d Tracks from position %d.", said, len(tracks), pos)
}

// savedPlaylist sums up a playlist save that queued its items itself, as
// pending items, and ended with err: nil, or cancelled. off says
// downloading links was switched off, which stopped it.
func (r *Router) savedPlaylist(res downloads.Result, off bool, err error) string {
	name := "the playlist"
	if res.Playlist != nil {
		name = fmt.Sprintf("the Playlist %s (#%d)", res.Playlist.Name, res.Playlist.ID)
	}
	saved := len(res.Tracks)
	if err != nil {
		return fmt.Sprintf("Stopped saving %s: %d %s saved.", name, saved, plural(saved, "item was", "items were"))
	}
	if off && res.Stopped == 0 {
		// Stopped after its last item: say why all the same.
		return fmt.Sprintf("Saved %s: %d new %s in the Library. %s", name, res.Added, plural(res.Added, "Track", "Tracks"),
			r.o.Forced.Reason(feature.Downloads))
	}
	if saved == 0 {
		return "Nothing of " + name + " was saved: " + strings.TrimPrefix(r.shortfall(res), ", ") + "."
	}
	return fmt.Sprintf("Saved %s: %d new %s in the Library", name, res.Added, plural(res.Added, "Track", "Tracks")) +
		r.shortfall(res) + "."
}

// shortfall says, each after ", ", how many of a playlist's items
// couldn't be downloaded and how many weren't started, and why; "" if
// none.
func (r *Router) shortfall(res downloads.Result) string {
	var said string
	if res.Failed > 0 {
		said += fmt.Sprintf(", %d %s couldn't be downloaded", res.Failed, plural(res.Failed, "item", "items"))
	}
	if res.Stopped > 0 {
		said += fmt.Sprintf(", %d %s started: %s", res.Stopped, plural(res.Stopped, "item wasn't", "items weren't"),
			strings.TrimSuffix(r.o.Forced.Reason(feature.Downloads), "."))
	}
	return said
}

// plural is one if n is 1, else many.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
