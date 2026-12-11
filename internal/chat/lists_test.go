package chat_test

import (
	"strings"
	"testing"
)

// fromAPlaylist is a link to a video opened from inside a playlist.
const fromAPlaylist = "https://www.youtube.com/watch?v=abc&list=PLx1&index=3"

func TestAVideoFromAPlaylistSaysHowToQueueThePlaylist(t *testing.T) {
	b, p, _, _ := newLinkBot(t, both...)
	const want = "send !qytstream https://www.youtube.com/playlist?list=PLx1"
	for _, cmd := range []string{"!ytstream ", "!qytstream "} {
		got := b.say(bobTS, cmd+fromAPlaylist)
		if !strings.Contains(got, "part of a playlist") || !strings.Contains(got, want) {
			t.Errorf("%s = %q, want it to say %q", cmd, got, want)
		}
	}
	if p.playing == nil || len(p.queue) != 1 {
		t.Errorf("playing %+v, queue %+v, want the one Stream each time", p.playing, p.queue)
	}
	if got := b.say(bobTS, "!ytstream https://www.youtube.com/watch?v=abc&list=RDabc"); strings.Contains(got, "playlist") {
		t.Errorf("!ytstream with a Mix = %q, want no playlist to queue", got)
	}
}

func TestAVideoFromAPlaylistSavedSaysHowToSaveThePlaylist(t *testing.T) {
	b, _, _ := newDownloadBot(t, downloadPerms...)
	got := b.say(bobTS, "!yt "+fromAPlaylist)
	if !strings.Contains(got, "Saved") || !strings.Contains(got, "send !qyt https://www.youtube.com/playlist?list=PLx1") {
		t.Errorf("!yt = %q, want it to say how to save the playlist", got)
	}
}
