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

func TestSomeoneOnFluxerIsAGuestEvenWithALinkedUID(t *testing.T) {
	b := newBot(t, "!")
	b.link(aliceTS)
	if got := b.say(aliceTS, "!stop"); got != "stopped" {
		t.Fatalf("the linked Owner on TeamSpeak: !stop = %q, want stopped", got)
	}
	b.onFluxer("!")

	// Someone else, whose Fluxer ID happens to be alice's UID.
	got := b.say(aliceTS, "!stop")

	if got == "stopped" {
		t.Error("a Fluxer account passed for the User with the same UID")
	}
	if strings.Contains(got, "!link") {
		t.Errorf("refusal = %q, want no pointer to !link, which doesn't work here", got)
	}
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

func TestLinkingAndResettingDontWorkOnFluxerYet(t *testing.T) {
	b := newBot(t, "!")
	var w whispers
	b.r = chat.New(chat.Options{Store: b.db, SourceURL: sourceURL, PublicURL: publicURL, Whisper: w.send,
		Now: func() time.Time { return now }}, stop)
	b.link(aliceTS)
	teamSpeak := b.onFluxer(".")
	code, _, err := b.db.CreateLinkCode(t.Context(), b.owner.ID, now)
	if err != nil {
		t.Fatal(err)
	}

	for _, text := range []string{".link " + code, ".link", ".reset"} {
		for _, private := range []bool{true, false} {
			got := b.r.Handle(t.Context(), b.in.ID, voice.Message{Text: text, From: aliceTS, Private: private})
			if !strings.Contains(got, "Fluxer") || strings.Contains(got, publicURL) || strings.Contains(got, "alice") {
				t.Errorf("%s (private: %t) = %q, want it to say that this doesn't work on Fluxer yet", text, private, got)
			}
		}
	}
	if len(w.to) != 0 {
		t.Errorf("private messages = %q, want none", w.text)
	}
	if help := b.say(stranger, ".help"); strings.Contains(help, ".link") || strings.Contains(help, ".reset") || !strings.Contains(help, ".source") {
		t.Errorf("help = %q, want .source but neither .link nor .reset", help)
	}

	// The code wasn't used up.
	b.in = teamSpeak
	b.r = chat.New(chat.Options{Store: b.db, SourceURL: sourceURL, Now: func() time.Time { return now }}, stop)
	if got := b.say(stranger, "!link "+code); !strings.Contains(got, "alice") {
		t.Errorf("!link on TeamSpeak afterwards = %q, want it to link to alice", got)
	}
}

func TestLinkCommandsOnFluxerDontAskToLinkFirst(t *testing.T) {
	b, _, l, _ := newLinkBot(t, both...)
	b.onFluxer("!")
	role, err := b.db.CreateRole(t.Context(), "Streamer", both, now)
	if err != nil {
		t.Fatal(err)
	}
	b.controller = role
	b.grant(access.Grant{Subject: access.Subject{Kind: access.SubjectGuests}})

	got := b.say(aliceTS, "!ytstream https://x/song")

	if !strings.Contains(got, "Fluxer") || strings.Contains(got, "!link") || len(l.asked) != 0 {
		t.Errorf("!ytstream = %q, want a refusal that names Fluxer and doesn't point to !link", got)
	}
}
