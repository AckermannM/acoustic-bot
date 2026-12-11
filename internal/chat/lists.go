package chat

import (
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// partOf is what an answer adds when link named a video and the playlist
// it was opened from: only the video played (ADR-0005), and the command
// named name, sent the playlist's own link, queues all of it. "" if link
// named no such playlist.
func partOf(c Call, link, name string) string {
	list := ytdlp.PlaylistOf(link)
	if list == "" {
		return ""
	}
	return " It was part of a playlist: to queue the whole playlist, send " + c.Prefix() + name + " " + list
}
