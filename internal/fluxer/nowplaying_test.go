package fluxer_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	fluxergo "github.com/invaliduser231/fluxer-go"
)

func TestAnAnnouncementGoesToTheChatOfTheVoiceChannel(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	if err := session.SendChannelMessage(t.Context(), "Now playing: New Order – Blue Monday"); err != nil {
		t.Fatal(err)
	}
	if err := session.Move(t.Context(), "12", ""); err != nil {
		t.Fatal(err)
	}
	// Whatever a title says stays text on one line, and notifies nobody.
	if err := session.SendChannelMessage(t.Context(), "Now playing: @everyone **loud**\n# <@501>"); err != nil {
		t.Fatal(err)
	}
	if got := sent(s, "11"); !slices.Equal(got, []string{`Now playing\: New Order – Blue Monday`}) {
		t.Errorf("sent to the first channel: %q", got)
	}
	want := `Now playing\: \@everyone \*\*loud\*\* \# \<\@501\>`
	if got := sent(s, "12"); !slices.Equal(got, []string{want}) {
		t.Errorf("sent to the next channel: %q, want %q", got, want)
	}
	for _, r := range s.API.Requests() {
		if r.Method == http.MethodPost && strings.HasSuffix(r.Path, "/messages") &&
			!strings.Contains(r.Body, `"allowed_mentions":{"parse":[],"replied_user":false}`) {
			t.Errorf("an announcement may mention people: %s", r.Body)
		}
	}
	for _, m := range s.API.Messages("12") {
		if m.Flags&fluxergo.FlagSuppressEmbeds == 0 {
			t.Error("an announcement shows previews of links")
		}
	}
}

func TestTheCustomStatusShowsWhatPlaysAndIsCleared(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	show := func(text string) {
		t.Helper()
		if err := session.SetDescription(t.Context(), text); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Now()
	show("♪ One")
	eventually(t, "the status is set", func() bool { return len(s.CustomStatuses()) == 1 })
	// Fluxer drops all but five changes in 20 seconds without a word, so
	// quick ones are left out, but never the last.
	for range 10 {
		show("♪ Skipped")
	}
	show("")
	for deadline := time.Now().Add(15 * time.Second); len(s.CustomStatuses()) < 2 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if got, want := s.CustomStatuses(), []string{"♪ One", ""}; !slices.Equal(got, want) {
		t.Errorf("custom statuses = %q, want %q", got, want)
	}
	if took := time.Since(started); took < 4*time.Second {
		t.Errorf("changed again after %s, want at most five changes in 20 seconds", took)
	}
}

func TestTheCustomStatusFitsFluxer(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	if err := session.SetDescription(t.Context(), "♪ two\nlines "+strings.Repeat("😀", 100)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the status is set", func() bool { return len(s.CustomStatuses()) == 1 })
	got := s.CustomStatuses()[0]
	if n := len(utf16.Encode([]rune(got))); n > 128 || n < 120 {
		t.Errorf("the status has %d UTF-16 units, want close to 128 at most", n)
	}
	if !strings.HasPrefix(got, "♪ two lines 😀") || !strings.HasSuffix(got, "😀…") {
		t.Errorf("status = %q, want it on one line and cut", got)
	}
}

// The gateway session outlives the Session by up to a minute, with its status.
func TestNoCustomStatusIsLeftAfterDisconnecting(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	if err := session.SetDescription(t.Context(), "♪ One"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the status is set", func() bool { return len(s.CustomStatuses()) == 1 })
	if err := session.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the status is cleared", func() bool { return slices.Equal(s.CustomStatuses(), []string{"♪ One", ""}) })
	if err := session.SetDescription(t.Context(), "♪ Two"); err == nil {
		t.Error("a Session that ended still takes a status")
	}
}

// What was sent just before the gateway connection dropped may be lost.
func TestTheCustomStatusIsSetAgainAfterTheGatewayConnectionDropped(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	if err := session.SetDescription(t.Context(), "♪ One"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the status is set", func() bool { return len(s.CustomStatuses()) == 1 })
	s.API.Drop()
	for deadline := time.Now().Add(20 * time.Second); len(s.CustomStatuses()) < 2 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if got := s.CustomStatuses(); !slices.Equal(got, []string{"♪ One", "♪ One"}) {
		t.Errorf("custom statuses = %q, want the same one again", got)
	}
}
