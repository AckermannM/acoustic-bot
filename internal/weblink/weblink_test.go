package weblink_test

import (
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/weblink"
)

func TestOnlyHTTPAndHTTPSLinksWithAHostAreWebLinks(t *testing.T) {
	for s, want := range map[string]bool{
		"https://www.youtube.com/watch?v=abc": true,
		"http://radio.example.org:8000/live":  true,
		"file:///etc/passwd":                  false,
		"ytsearch:never gonna":                false,
		"/music/song.mp3":                     false,
		"https://":                            false,
		"rtmp://example.org/live":             false,
		"":                                    false,
	} {
		if got := weblink.Valid(s); got != want {
			t.Errorf("Valid(%q) = %v, want %v", s, got, want)
		}
	}
}
