package chat_test

import (
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/chat"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// onFluxer makes b's Instance one on Fluxer. The TeamSpeak one stays.
func (b *bot) onFluxer(prefix string) (teamSpeak store.Instance) {
	b.t.Helper()
	teamSpeak = b.in
	in, err := b.db.CreateInstance(b.t.Context(), store.InstanceSettings{
		Name: "Stage", Nickname: "Stage Bot", ServerAddress: "https://fluxer.example.org", CommandPrefix: prefix,
	}, store.InstanceIdentity{Platform: voice.Fluxer, Secret: "token"}, now)
	if err != nil {
		b.t.Fatal(err)
	}
	b.in = in
	return teamSpeak
}

func TestGuestGrantsApplyOnFluxer(t *testing.T) {
	t.Run("Host-wide", func(t *testing.T) {
		b := newBot(t, "!")
		b.onFluxer("!")
		b.grant(access.Grant{Subject: access.Subject{Kind: access.SubjectGuests}})
		if got := b.say(stranger, "!stop"); got != "stopped" {
			t.Errorf("!stop = %q, want stopped", got)
		}
	})
	t.Run("one Instance", func(t *testing.T) {
		b := newBot(t, "!")
		teamSpeak := b.onFluxer("!")
		b.grant(access.Grant{Subject: access.Subject{Kind: access.SubjectGuests}, Instance: b.in.ID})
		if got := b.say(stranger, "!stop"); got != "stopped" {
			t.Errorf("!stop on the Fluxer Instance = %q, want stopped", got)
		}
		b.in = teamSpeak
		if got := b.say(stranger, "!stop"); got == "stopped" {
			t.Error("the Fluxer Instance's Grant applied on the TeamSpeak Instance")
		}
	})
	t.Run("another Instance", func(t *testing.T) {
		b := newBot(t, "!")
		teamSpeak := b.onFluxer("!")
		b.grant(access.Grant{Subject: access.Subject{Kind: access.SubjectGuests}, Instance: teamSpeak.ID})
		if got := b.say(stranger, "!stop"); got == "stopped" {
			t.Error("the TeamSpeak Instance's Grant applied on the Fluxer Instance")
		}
	})
}

// anna is someone on a Fluxer installation.
var anna = voice.Speaker{ID: "501", UID: "501", Nickname: "Anna"}

// moveTo makes b's Instance another one on Fluxer, at that address.
func (b *bot) moveTo(address, community string) {
	b.t.Helper()
	in, err := b.db.CreateInstance(b.t.Context(), store.InstanceSettings{
		Name: "At " + address, Nickname: "Bot", ServerAddress: address, CommandPrefix: "!",
	}, store.InstanceIdentity{Platform: voice.Fluxer, Secret: "token " + address + community, Community: community}, now)
	if err != nil {
		b.t.Fatal(err)
	}
	b.in = in
}

// linkCode returns a code that links to the Owner alice.
func (b *bot) linkCode() string {
	b.t.Helper()
	code, _, err := b.db.CreateLinkCode(b.t.Context(), b.owner.ID, now)
	if err != nil {
		b.t.Fatal(err)
	}
	return code
}

func TestAFluxerAccountLinkedInOneCommunityCountsInAllOfItsInstallationAndNoOther(t *testing.T) {
	b := newBot(t, "!")
	teamSpeak := b.onFluxer("!")
	if got := b.say(anna, "!stop"); got == "stopped" || !strings.Contains(got, "!link") {
		t.Fatalf("before linking: !stop = %q, want a refusal that points to !link", got)
	}

	if got := b.say(anna, "!link "+b.linkCode()); !strings.Contains(got, "alice") {
		t.Fatalf("!link = %q, want it to link to alice", got)
	}

	if got := b.say(anna, "!stop"); got != "stopped" {
		t.Errorf("after linking: !stop = %q, want the Owner's Permissions", got)
	}
	// The same installation, however its address is written.
	b.moveTo("Fluxer.example.org:443/", "2")
	if got := b.say(anna, "!stop"); got != "stopped" {
		t.Errorf("in another community of the installation: !stop = %q, want stopped", got)
	}
	// Whoever has the same user ID elsewhere is somebody else.
	for _, address := range []string{"https://fluxer.example.com", "http://fluxer.example.org", "https://fluxer.example.org:8443"} {
		b.moveTo(address, "1")
		if got := b.say(anna, "!stop"); got == "stopped" {
			t.Errorf("user 501 of %s passed for the one of https://fluxer.example.org", address)
		}
		if got := b.say(anna, "!reset"); strings.Contains(got, "alice") || !strings.Contains(got, "isn't linked") {
			t.Errorf("!reset from user 501 of %s = %q, want it to say they aren't linked", address, got)
		}
	}
	b.in = teamSpeak
	if got := b.say(anna, "!stop"); got == "stopped" {
		t.Error("UID 501 on TeamSpeak passed for the Fluxer account")
	}
}

func TestATeamSpeakIdentityIsNobodysOnFluxer(t *testing.T) {
	b := newBot(t, "!")
	b.link(aliceTS)
	teamSpeak := b.onFluxer("!")
	if got := b.say(aliceTS, "!stop"); got == "stopped" {
		t.Error("a Fluxer account passed for the User with the same UID on TeamSpeak")
	}

	// A User can have both.
	if got := b.say(anna, "!link "+b.linkCode()); !strings.Contains(got, "alice") {
		t.Fatalf("!link = %q, want it to link to alice", got)
	}
	if got := b.say(anna, "!stop"); got != "stopped" {
		t.Errorf("on Fluxer: !stop = %q, want stopped", got)
	}
	b.in = teamSpeak
	if got := b.say(aliceTS, "!stop"); got != "stopped" {
		t.Errorf("on TeamSpeak: !stop = %q, want stopped", got)
	}
}

func TestACodeSentInTheVoiceChannelOnFluxerIsUsedUpAtOnce(t *testing.T) {
	b := newBot(t, "!")
	b.onFluxer("!")
	code := b.linkCode()

	got := b.r.Handle(t.Context(), b.in.ID, voice.Message{Text: "!link " + code, From: anna, ChannelID: "11"})

	if !strings.Contains(got, "alice") {
		t.Errorf("!link in the channel = %q, want it to link as on TeamSpeak", got)
	}
	// Someone who read it there gets nothing.
	other := voice.Speaker{ID: "502", UID: "502", Nickname: "Other"}
	if got := b.say(other, "!link "+code); strings.Contains(got, "alice") {
		t.Errorf("the same code from somebody else = %q, want it refused", got)
	}
	if got := b.say(other, "!stop"); got == "stopped" {
		t.Error("somebody else was linked with a used code")
	}
}

func TestResetOnFluxerWorksByDirectMessageOnly(t *testing.T) {
	b := newBot(t, "!")
	var w whispers
	b.r = chat.New(chat.Options{Store: b.db, SourceURL: sourceURL, PublicURL: publicURL, Whisper: w.send,
		Now: func() time.Time { return now }}, stop)
	b.onFluxer("!")
	b.say(anna, "!link "+b.linkCode())

	got := b.r.Handle(t.Context(), b.in.ID, voice.Message{Text: "!reset", From: anna, ChannelID: "11"})
	if strings.Contains(got, publicURL) || !strings.Contains(got, "in a private message") || len(w.to) != 0 {
		t.Errorf("!reset in the channel = %q (and %q privately), want it to ask for a private message", got, w.text)
	}

	got = b.say(anna, "!reset")
	_, token, ok := strings.Cut(got, publicURL+"/reset-password#")
	if !ok {
		t.Fatalf("!reset by direct message = %q, want a link", got)
	}
	if u, err := b.db.ResetPassword(t.Context(), token, "new-hash", now.Add(time.Minute)); err != nil || u.ID != b.owner.ID {
		t.Errorf("reset with the link's token = %+v, %v; want alice", u, err)
	}
}

func TestALinkedUserPlaysLinksOnFluxer(t *testing.T) {
	b, p, l, _ := newLinkBot(t, both...)
	b.onFluxer("!")
	if got := b.say(anna, "!ytstream https://x/song"); !strings.Contains(got, "!link") || len(l.asked) != 0 {
		t.Errorf("!ytstream from someone unlinked = %q, want a refusal", got)
	}
	k := voice.Fluxer.IdentityKey(b.in.Settings.ServerAddress, anna.UID)
	if _, err := b.db.LinkVoiceIdentity(t.Context(), b.owner.ID, k, now); err != nil {
		t.Fatal(err)
	}

	got := b.say(anna, "!ytstream <https://x/song>")

	if len(l.asked) != 1 || l.asked[0] != b.owner.ID || p.playing == nil || p.playing.URL != "https://x/song" {
		t.Errorf("!ytstream = %q, asked for %v, playing %+v; want alice's Stream", got, l.asked, p.playing)
	}
}
