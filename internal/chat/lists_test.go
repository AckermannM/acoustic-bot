package chat_test

import (
	"strings"
	"testing"
)

// fromAPlaylist is a link to a video opened from inside a playlist, which
// the fakes' lookup reports (as yt-dlp's Info.List does) as wholePlaylist.
const (
	fromAPlaylist = "https://x/video-from-a-playlist"
	wholePlaylist = "https://x/whole-playlist"
)

// listOf is the playlist a lookup of link reports it named besides its
// video.
func listOf(link string) string {
	if link == fromAPlaylist {
		return wholePlaylist
	}
	return ""
}

func TestAVideoFromAPlaylistSaysHowToQueueThePlaylist(t *testing.T) {
	b, p, _, _ := newLinkBot(t, both...)
	const want = "send !qytstream " + wholePlaylist
	for _, cmd := range []string{"!ytstream ", "!qytstream "} {
		got := b.say(bobTS, cmd+fromAPlaylist)
		if !strings.Contains(got, "part of a playlist") || !strings.Contains(got, want) {
			t.Errorf("%s = %q, want it to say %q", cmd, got, want)
		}
	}
	if p.playing == nil || len(p.queue) != 1 {
		t.Errorf("playing %+v, queue %+v, want the one Stream each time", p.playing, p.queue)
	}
	if got := b.say(bobTS, "!ytstream https://x/song"); strings.Contains(got, "playlist") {
		t.Errorf("!ytstream with a plain link = %q, want no playlist to queue", got)
	}
}

func TestAVideoFromAPlaylistSavedSaysHowToSaveThePlaylist(t *testing.T) {
	b, _, _ := newDownloadBot(t, downloadPerms...)
	got := b.say(bobTS, "!yt "+fromAPlaylist)
	if !strings.Contains(got, "Saved") || !strings.Contains(got, "send !qyt "+wholePlaylist) {
		t.Errorf("!yt = %q, want it to say how to save the playlist", got)
	}
}
