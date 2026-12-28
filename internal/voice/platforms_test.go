package voice_test

import (
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

func TestAddressesCompareHoweverTheyAreWritten(t *testing.T) {
	for _, c := range []struct {
		platform voice.PlatformID
		addr     string
		want     string
	}{
		{voice.TeamSpeak3, " TS.Example.org ", "ts.example.org:9987"},
		{voice.TeamSpeak3, "ts.example.org:9988", "ts.example.org:9988"},
		{voice.TeamSpeak3, "[2001:DB8::1]", "[2001:db8::1]:9987"},
		{voice.TeamSpeak3, "", ""},
		{voice.Fluxer, "Fluxer.example.org", "https://fluxer.example.org"},
		{voice.Fluxer, " HTTPS://Fluxer.example.org:443/ ", "https://fluxer.example.org"},
		{voice.Fluxer, "fluxer.example.org:8443", "https://fluxer.example.org:8443"},
		{voice.Fluxer, "http://fluxer.example.org:80", "http://fluxer.example.org"},
		{voice.Fluxer, "https://[2001:db8::443]", "https://[2001:db8::443]"},
		{voice.Fluxer, " ", ""},
	} {
		if got := c.platform.NormaliseAddress(c.addr); got != c.want {
			t.Errorf("%s: %q = %q, want %q", c.platform, c.addr, got, c.want)
		}
	}
}

func TestOnlyThePlatformsOwnLinkMarkupIsTakenOff(t *testing.T) {
	for _, c := range []struct {
		platform voice.PlatformID
		text     string
		want     string
	}{
		{voice.TeamSpeak3, "[URL]https://x/song[/URL]", "https://x/song"},
		{voice.TeamSpeak3, "[url=https://x/song]a song[/url]", "https://x/song"},
		{voice.TeamSpeak3, "https://x/song", "https://x/song"},
		{voice.Fluxer, "[URL]https://x/song[/URL]", "[URL]https://x/song[/URL]"},
		{voice.Fluxer, "https://x/a_(b)?c=*d*", "https://x/a_(b)?c=*d*"},
		{voice.Fluxer, "<https://x/song>", "https://x/song"},
		{voice.Fluxer, "[a song](https://x/song)", "https://x/song"},
		{voice.Fluxer, "[a song](<https://x/song_(live)>)", "https://x/song_(live)"},
		{voice.Fluxer, "[a song](https://x/song_(live))", "https://x/song_(live)"},
		{voice.Fluxer, "", ""},
	} {
		if got := c.platform.PlainLink(c.text); got != c.want {
			t.Errorf("%s: %q = %q, want %q", c.platform, c.text, got, c.want)
		}
	}
}
