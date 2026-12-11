package chat

// wholePlaylistNote is what an answer adds when the link named a video
// and list, the playlist it was opened from, as the lookup found
// (linkjobs.Outcome.List): only the video played (ADR-0005), and the
// command named name, sent the playlist's own link, queues all of it. ""
// if there is no such playlist.
func wholePlaylistNote(c Call, list, name string) string {
	if list == "" {
		return ""
	}
	return " It was part of a playlist: to queue the whole playlist, send " + c.Prefix() + name + " " + list
}
