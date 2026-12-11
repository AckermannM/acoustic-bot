package server

import "github.com/AckermannM/acoustic-bot/internal/ytdlp"

// partOf names the playlist a link was opened from when it named a video
// and that playlist: only the video plays or is saved (ADR-0005), and the
// playlist's own link queues all of it.
type partOf struct {
	// List is the playlist's own link; left out if the link named none.
	List string `json:"list,omitempty"`
}

func partOfLink(link string) partOf { return partOf{List: ytdlp.PlaylistOf(link)} }

// streamedInfo is the Instance after a link played, and the playlist the
// link named besides its video.
type streamedInfo struct {
	instanceInfo
	partOf
}
