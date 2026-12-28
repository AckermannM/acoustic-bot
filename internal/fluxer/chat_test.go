package fluxer_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	fluxergo "github.com/invaliduser231/fluxer-go"
)

// heard returns the next message the Session delivers.
func heard(t *testing.T, s voice.Session) voice.Message {
	t.Helper()
	select {
	case m := <-s.Messages():
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message was delivered")
		return voice.Message{}
	}
}

// sent returns the text of the messages the bot sent to a channel.
func sent(s *fluxerfake.Server, channel string) []string {
	out := []string{}
	for _, m := range s.API.Messages(channel) {
		out = append(out, m.Content)
	}
	return out
}

func TestAMessageInTheInstancesVoiceChannelIsAnsweredThere(t *testing.T) {
	s := newServer(t)
	anna := s.AddPerson("1", "501", "anna", "Anna B")
	session := connect(t, s)

	s.Say("1", "11", anna, "!playing")

	m := heard(t, session)
	want := voice.Message{Text: "!playing", ChannelID: "11", From: voice.Speaker{ID: "501", UID: "501", Nickname: "Anna B"}}
	if m.Text != want.Text || m.Private || m.ChannelID != want.ChannelID || m.From.ID != want.From.ID ||
		m.From.UID != want.From.UID || m.From.Nickname != want.From.Nickname || len(m.From.ServerGroups) != 0 {
		t.Errorf("message = %+v, want %+v", m, want)
	}
	// The answer stays with the question, even if the bot has moved on.
	if err := session.Move(t.Context(), "12", ""); err != nil {
		t.Fatal(err)
	}
	if err := session.Reply(t.Context(), m, "Nothing is playing."); err != nil {
		t.Fatal(err)
	}
	if got := sent(s, "11"); !slices.Equal(got, []string{"Nothing is playing."}) {
		t.Errorf("sent to the channel: %q", got)
	}
	if got := sent(s, "12"); len(got) != 0 {
		t.Errorf("sent to the bot's new channel: %q, want nothing", got)
	}
}

func TestADirectMessageIsAnsweredDirectly(t *testing.T) {
	s := newServer(t)
	anna := s.AddPerson("1", "501", "anna", "")
	session := connect(t, s)

	s.SayDirectly(anna, "!help")

	m := heard(t, session)
	if !m.Private || m.Text != "!help" || m.From.UID != "501" || m.From.Nickname != "anna" {
		t.Errorf("message = %+v, want a private !help from anna", m)
	}
	if err := session.Reply(t.Context(), m, "Hello."); err != nil {
		t.Fatal(err)
	}
	// One the Session begins itself, as an answer to something said in the
	// channel.
	if err := session.Reply(t.Context(), voice.Message{From: m.From, Private: true}, "Psst."); err != nil {
		t.Fatal(err)
	}
	if got := sent(s, fluxerfake.DirectChannel("501")); !slices.Equal(got, []string{"Hello.", "Psst."}) {
		t.Errorf("sent directly: %q", got)
	}
	if got := sent(s, "11"); len(got) != 0 {
		t.Errorf("sent to the channel: %q, want nothing", got)
	}
}

func TestOnlyTheCurrentVoiceChannelsChatIsRead(t *testing.T) {
	s := newServer(t)
	anna := s.AddPerson("1", "501", "anna", "")
	session := connect(t, s)
	s.Say("1", "30", anna, "a text channel")
	s.Say("1", "12", anna, "another voice channel")
	s.Say("1", "11", anna, "one")
	if m := heard(t, session); m.Text != "one" {
		t.Errorf("read %q, want only what is said in the bot's channel", m.Text)
	}

	if err := session.Move(t.Context(), "12", ""); err != nil {
		t.Fatal(err)
	}
	s.Say("1", "11", anna, "the channel it left")
	s.Say("1", "12", anna, "two")
	if m := heard(t, session); m.Text != "two" {
		t.Errorf("after a move: read %q, want only what is said in the new channel", m.Text)
	}
}

func TestWhatBotsAndTheServerSayIsIgnored(t *testing.T) {
	s := newServer(t)
	anna := s.AddPerson("1", "501", "anna", "")
	session := connect(t, s)
	s.Say("1", "11", fluxergo.User{ID: fluxerfake.BotID, Username: "music"}, "itself, not marked as a bot")
	s.Say("1", "11", fluxergo.User{ID: "601", Username: "other", Bot: true}, "another bot")
	s.API.Dispatch("MESSAGE_CREATE", fluxergo.MessageCreate{Message: fluxergo.Message{
		ID: "2", GuildID: "1", ChannelID: "11", Author: fluxergo.User{ID: "602"}, WebhookID: "602", Content: "a webhook"}})
	s.API.Dispatch("MESSAGE_CREATE", fluxergo.MessageCreate{Message: fluxergo.Message{
		ID: "3", GuildID: "1", ChannelID: "11", Author: anna, Type: 7, Content: "a system message"}})
	s.API.Dispatch("MESSAGE_CREATE", fluxergo.MessageCreate{ChannelType: fluxergo.ChannelGroupDM, Message: fluxergo.Message{
		ID: "4", ChannelID: "700", Author: anna, Content: "a group"}})
	s.API.Dispatch("MESSAGE_CREATE", fluxergo.MessageCreate{Message: fluxergo.Message{
		ID: "5", GuildID: "1", ChannelID: "11", Author: anna, Type: fluxergo.MessageReply, Content: "a reply"}})
	if m := heard(t, session); m.Text != "a reply" {
		t.Errorf("read %q, want only what people write", m.Text)
	}
}

func TestADirectMessageFromOutsideTheCommunityIsIgnored(t *testing.T) {
	s := newServer(t)
	// The bot account is in another community too, from where people can
	// write to it.
	s.AddCommunity("2", "Strangers")
	mallory := s.AddPerson("2", "666", "mallory", "")
	anna := s.AddPerson("1", "501", "anna", "")
	session := connect(t, s)

	s.SayDirectly(mallory, "!stop")
	s.SayDirectly(anna, "!help")

	if m := heard(t, session); m.From.UID != "501" {
		t.Errorf("read %+v, want nothing from outside the Instance's community", m)
	}
}

func TestAnAnswerPingsNobodyAndHasNoMarkup(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	for _, c := range []struct{ text, want string }{
		{"Playing @everyone <@501> <@&40> <#30>.", `Playing \@everyone \<\@501\> \<\@&40\> \<\#30\>.`},
		{"Playing [free](https://evil.example) now.", `Playing \[free\]\(<https://evil.example>\) now.`},
		{"**loud** __a__ ~~b~~ `c` ||d|| :smile: \\*", `\*\*loud\*\* \_\_a\_\_ \~\~b\~\~ \` + "`c" + `\` + "`" + ` \|\|d\|\| \:smile\: \\\*`},
		{"Queue:\n1. One\n  12. Two\n# Three\r- Four\r\n> Five 6. x", "Queue\\:\n1\\. One\n  12\\. Two\n\\# Three\n\\- Four\n\\> Five 6. x"},
		// Links work and keep their characters, in a form without a preview.
		{"Source code: https://example.org/a_b*c*?d=~e#f.", `Source code\: <https://example.org/a_b*c*?d=~e#f>.`},
		{"Reading https://x.example/song_(live) …", `Reading <https://x.example/song_(live)> …`},
		{"(https://bücher.example:8080)", `\(<https://bücher.example:8080>\)`},
		{"https://x.example/<@501>", `<https://x.example/>\<\@501\>`},
		{"https://**x**", `https\://\*\*x\*\*`},
	} {
		if err := session.Reply(t.Context(), voice.Message{ChannelID: "11"}, c.text); err != nil {
			t.Fatal(err)
		}
		got := s.API.Messages("11")
		if last := got[len(got)-1]; last.Content != c.want {
			t.Errorf("%q\n is sent as %q\n     want %q", c.text, last.Content, c.want)
		}
	}
	for _, r := range s.API.Requests() {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.Path, "/messages") {
			continue
		}
		var body struct {
			Allowed map[string]json.RawMessage `json:"allowed_mentions"`
			Flags   int                        `json:"flags"`
		}
		if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
			t.Fatal(err)
		}
		if string(body.Allowed["parse"]) != "[]" || body.Allowed["users"] != nil || body.Allowed["roles"] != nil {
			t.Errorf("allowed_mentions = %s, want nobody", body.Allowed)
		}
		if body.Flags&fluxergo.FlagSuppressEmbeds == 0 {
			t.Error("links show previews")
		}
	}
}

func TestAnAnswerTooLongForFluxerIsCut(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	// Two UTF-16 units each, and every * is escaped.
	if err := session.Reply(t.Context(), voice.Message{ChannelID: "11"}, strings.Repeat("🎵*", 3000)); err != nil {
		t.Fatal(err)
	}
	got := sent(s, "11")[0]
	if n := len(utf16.Encode([]rune(got))); n > 4000 || n < 3990 {
		t.Errorf("sent %d UTF-16 units, want just under 4000", n)
	}
	if !strings.HasSuffix(got, "…") || strings.HasSuffix(got, `\…`) {
		t.Errorf("ends in %q, want … after a whole character", got[len(got)-10:])
	}
}

func TestChatEndsWithTheSession(t *testing.T) {
	s := newServer(t)
	anna := s.AddPerson("1", "501", "anna", "")
	session := connect(t, s)
	if err := session.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.SayDirectly(anna, "!help")
	if m, open := <-session.Messages(); open {
		t.Errorf("read %+v after Disconnect", m)
	}
	if err := session.Reply(t.Context(), voice.Message{ChannelID: "11"}, "too late"); err == nil {
		t.Error("a Session that ended still answers")
	}
}
