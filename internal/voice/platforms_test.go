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

func TestAVoiceIdentityIsKnownByItsPlatformAndInstallation(t *testing.T) {
	fluxer := voice.IdentityKey{Platform: voice.Fluxer, Installation: "https://fluxer.example.org", UID: "501"}
	for _, addr := range []string{"https://fluxer.example.org", " HTTPS://Fluxer.Example.org:443/ ", "fluxer.example.org"} {
		if got := voice.Fluxer.IdentityKey(addr, "501"); got != fluxer || !got.Valid() {
			t.Errorf("on Fluxer at %q = %+v (valid: %t), want %+v", addr, got, got.Valid(), fluxer)
		}
	}
	// A TeamSpeak UID is the same person on every Voice server.
	teamSpeak := voice.IdentityKey{Platform: voice.TeamSpeak3, UID: "501"}
	for _, addr := range []string{"ts.example.org", "ts.example.com:9988", ""} {
		if got := voice.TeamSpeak3.IdentityKey(addr, "501"); got != teamSpeak || !got.Valid() {
			t.Errorf("on TeamSpeak at %q = %+v (valid: %t), want %+v", addr, got, got.Valid(), teamSpeak)
		}
	}
}

func TestAnIdentityKeyThatNamesNobodyIsInvalid(t *testing.T) {
	for _, k := range []voice.IdentityKey{
		{},
		{UID: "501"},
		{Platform: "mumble", UID: "501"},
		{Platform: voice.TeamSpeak3},
		{Platform: voice.TeamSpeak3, Installation: "https://fluxer.example.org", UID: "501"},
		{Platform: voice.Fluxer, UID: "501"},
		{Platform: voice.Fluxer, Installation: "https://fluxer.example.org"},
		{Platform: voice.Fluxer, Installation: "https://Fluxer.example.org", UID: "501"},
		voice.Fluxer.IdentityKey("https://fluxer.example.org/community", "501"),
		voice.Fluxer.IdentityKey("https://me@fluxer.example.org", "501"),
		voice.Fluxer.IdentityKey("ftp://fluxer.example.org", "501"),
		voice.Fluxer.IdentityKey("https://", "501"),
	} {
		if k.Valid() {
			t.Errorf("%+v is valid", k)
		}
	}
}
