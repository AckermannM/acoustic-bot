package chat_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/chat"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

const publicURL = "https://music.example.org"

// withPublicURL gives b's Router the web UI's address.
func (b *bot) withPublicURL(u string) {
	b.r = chat.New(chat.Options{Store: b.db, SourceURL: sourceURL, PublicURL: u, Now: func() time.Time { return now }})
}

// link links speaker to the Owner alice.
func (b *bot) link(speaker voice.Speaker) {
	b.t.Helper()
	if _, err := b.db.LinkVoiceIdentity(b.t.Context(), b.owner.ID, voice.TeamSpeak3.IdentityKey("", speaker.UID), now); err != nil {
		b.t.Fatal(err)
	}
}

func TestResetSendsALinkedUserAResetLinkPrivately(t *testing.T) {
	b := newBot(t, "!")
	b.withPublicURL(publicURL)
	b.link(aliceTS)

	got := b.say(aliceTS, "!reset")

	prefix := publicURL + "/reset-password#"
	i := strings.Index(got, prefix)
	if i < 0 {
		t.Fatalf("!reset = %q, want a link starting %s", got, prefix)
	}
	token := strings.Fields(strings.NewReplacer("[URL]", " ", "[/URL]", " ").Replace(got[i+len(prefix):]))[0]
	u, err := b.db.ResetPassword(t.Context(), token, "new-hash", now.Add(time.Minute))
	if err != nil || u.ID != b.owner.ID {
		t.Errorf("reset with the link's token = %+v, %v; want alice", u, err)
	}
	if _, err := b.db.ResetPassword(t.Context(), token, "newer-hash", now.Add(2*time.Minute)); err == nil {
		t.Error("the link worked twice")
	}
}

// whispers records the private messages a Router sends on its own.
type whispers struct {
	to   []voice.Speaker
	text []string
}

func (w *whispers) send(_ context.Context, _ int64, to voice.Speaker, text string) error {
	w.to, w.text = append(w.to, to), append(w.text, text)
	return nil
}

func TestResetInTheChannelSendsTheLinkPrivatelyToTheSender(t *testing.T) {
	b := newBot(t, "!")
	var w whispers
	b.r = chat.New(chat.Options{Store: b.db, SourceURL: sourceURL, PublicURL: publicURL, Whisper: w.send, Now: func() time.Time { return now }})
	b.link(aliceTS)

	got := b.r.Handle(t.Context(), b.in.ID, voice.Message{Text: "!reset", From: aliceTS})

	if strings.Contains(got, publicURL) || !strings.Contains(got, "private message") {
		t.Errorf("!reset in the channel = %q, want no link and a word that it went privately", got)
	}
	if len(w.to) != 1 || w.to[0].ID != aliceTS.ID || !strings.Contains(w.text[0], publicURL+"/reset-password#") {
		t.Errorf("private messages = %+v %q, want the link to Alice alone", w.to, w.text)
	}
}

func TestResetInTheChannelWithoutPrivateMessagesSendsNoLink(t *testing.T) {
	b := newBot(t, "!")
	b.withPublicURL(publicURL)
	b.link(aliceTS)

	got := b.r.Handle(t.Context(), b.in.ID, voice.Message{Text: "!reset", From: aliceTS})

	if strings.Contains(got, publicURL) {
		t.Errorf("!reset in the channel = %q, want no link where others read it", got)
	}
	if !strings.Contains(got, "private") {
		t.Errorf("!reset in the channel = %q, want it to say to ask privately", got)
	}
}

func TestResetIsRefusedToAnUnlinkedIdentity(t *testing.T) {
	b := newBot(t, "!")
	b.withPublicURL(publicURL)

	got := b.say(stranger, "!reset")

	if strings.Contains(got, publicURL) || !strings.Contains(got, "!link") {
		t.Errorf("!reset from a stranger = %q, want a refusal pointing at !link", got)
	}
	if users, _ := b.db.Users(t.Context()); len(users) != 1 {
		t.Errorf("Users = %+v, want alice alone: chat registers no one", users)
	}
}

func TestResetWithoutTheWebUIsAddressSaysSo(t *testing.T) {
	b := newBot(t, "!")
	b.link(aliceTS)

	got := b.say(aliceTS, "!reset")

	if strings.Contains(got, "reset-password") || !strings.Contains(got, "web address") {
		t.Errorf("!reset without a public URL = %q, want it to say the Host has no web address", got)
	}
}
