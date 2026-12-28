package instance_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

func TestALateAnswerGoesWhereTheMessageWasSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &voicetest.Platform{Channels: channels}
		m := instance.NewManager(instance.Options{Platforms: voice.Platforms{voice.TeamSpeak3: p}, Backoff: backoff})
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		if err := m.Reply(t.Context(), 7, voice.Message{}, "too early"); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("Reply before connecting = %v, want ErrNotConnected", err)
		}
		m.Connect(7, cfg)
		synctest.Wait()

		msg := voice.Message{Text: "!ytstream x", Private: true, From: voice.Speaker{ID: "12", Nickname: "Alice"}}
		if err := m.Reply(t.Context(), 7, msg, "Playing x now."); err != nil {
			t.Fatal(err)
		}
		replies := p.Live()[0].Replies()
		if len(replies) != 1 || replies[0].To.From.ID != "12" || replies[0].Text != "Playing x now." {
			t.Errorf("replies = %+v, want the late answer to Alice", replies)
		}
	})
}

func TestAChatMessageIsAnsweredWhereItWasSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &voicetest.Platform{Channels: channels}
		var heardBy int64
		m := instance.NewManager(instance.Options{
			Platforms: voice.Platforms{voice.TeamSpeak3: p},
			Backoff:   backoff,
			Chat: func(_ context.Context, id int64, msg voice.Message) string {
				heardBy = id
				if msg.Text == "ignore me" {
					return ""
				}
				return "you said " + msg.Text + ", " + msg.From.Nickname
			},
		})
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		m.Connect(7, cfg)
		synctest.Wait()
		s := p.Live()[0]

		private := voice.Message{Text: "!help", Private: true, From: voice.Speaker{ID: "12", UID: "uid-a=", Nickname: "Alice"}}
		s.Say(private)
		s.Say(voice.Message{Text: "ignore me", From: voice.Speaker{ID: "13", Nickname: "Bob"}})
		synctest.Wait()

		if heardBy != 7 {
			t.Errorf("Chat heard by Instance %d, want 7", heardBy)
		}
		replies := s.Replies()
		if len(replies) != 1 {
			t.Fatalf("replies = %+v, want one", replies)
		}
		if r := replies[0]; r.To.From.ID != "12" || !r.To.Private || r.Text != "you said !help, Alice" {
			t.Errorf("reply = %+v, want a private answer to Alice", r)
		}
	})
}
