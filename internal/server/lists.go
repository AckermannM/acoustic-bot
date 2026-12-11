package server

// inPlaylist names the playlist a link was opened from when it named a
// video and that playlist, as the lookup found (linkjobs.Outcome.List):
// only the video plays or is saved (ADR-0005), and the playlist's own
// link queues all of it.
type inPlaylist struct {
	// PlaylistLink is the playlist's own link; left out if the link named
	// none.
	PlaylistLink string `json:"playlistLink,omitempty"`
}

// streamedInfo is the Instance after a link played, and the playlist the
// link named besides its video.
type streamedInfo struct {
	instanceInfo
	inPlaylist
}
