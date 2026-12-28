package fluxer_test

import (
	"slices"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// latest returns the room the bot joined last.
func latest(s *fluxerfake.Server) *fluxerfake.Room {
	rooms := s.Rooms()
	return rooms[len(rooms)-1]
}

func sendAll(t *testing.T, session voice.Session, frames ...string) {
	t.Helper()
	for _, f := range frames {
		if err := session.SendOpus([]byte(f)); err != nil {
			t.Fatalf("send %q: %v", f, err)
		}
	}
}

// checkAudio compares what the room got with the frames in want.
func checkAudio(t *testing.T, r *fluxerfake.Room, want ...string) {
	t.Helper()
	var got []string
	for _, f := range r.Audio() {
		got = append(got, string(f))
	}
	if !slices.Equal(got, want) {
		t.Errorf("the room of channel %s got %q, want %q", r.Channel, got, want)
	}
}

func TestMusicGoesToTheRoomOfTheSessionsChannel(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	first := latest(s)
	sendAll(t, session, "a", "b", "")
	if err := session.Move(t.Context(), "12", ""); err != nil {
		t.Fatal(err)
	}
	sendAll(t, session, "c")
	checkAudio(t, first, "a", "b", "")
	checkAudio(t, latest(s), "c")

	if err := session.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := session.SendOpus([]byte("d")); err == nil {
		t.Error("a Session that ended still takes audio")
	}
}

// From the moment Fluxer lets the bot into another channel, nobody hears the
// old room. The caller has to hold the music until the new one is there, or
// it would lose a second of it.
func TestMusicIsHeldBetweenTwoRooms(t *testing.T) {
	for name, move := range map[string]func(*fluxerfake.Server, voice.Session) error{
		"someone moves the bot": func(s *fluxerfake.Server, _ voice.Session) error { s.Drag("12"); return nil },
		"the bot moves":         func(_ *fluxerfake.Server, session voice.Session) error { return session.Move(t.Context(), "12", "") },
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			session := connect(t, s)
			first := latest(s)
			release := s.HoldRooms()
			defer release()
			moved := make(chan error, 1)
			go func() { moved <- move(s, session) }()

			eventually(t, "the audio is refused", func() bool { return session.SendOpus([]byte("old")) != nil })
			before := len(first.Audio())
			release()
			eventually(t, "the audio is taken again", func() bool { return session.SendOpus([]byte("new")) == nil })
			if err := <-moved; err != nil {
				t.Fatal(err)
			}
			if got := latest(s); got.Channel != "12" {
				t.Fatalf("the last room is that of channel %s, want 12", got.Channel)
			}
			checkAudio(t, latest(s), "new")
			if got := len(first.Audio()); got != before {
				t.Errorf("%d frames went to the old room after it was left", got-before)
			}
		})
	}
}

func TestARefusedMoveDoesntInterruptTheMusic(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	s.RefuseVoice("VOICE_CHANNEL_FULL")
	if err := session.Move(t.Context(), "12", ""); err == nil {
		t.Fatal("the refused move succeeded")
	}
	sendAll(t, session, "a")
	checkAudio(t, latest(s), "a")
}

func TestAChannelsBitrateFollowsItsSetting(t *testing.T) {
	s := newServer(t)
	session := connect(t, s)
	drain(session)
	louder := fluxerfake.VoiceChannel("11", "Loud", "20", 5)
	louder.GuildID, louder.Bitrate = "1", 128_000
	s.API.Dispatch("CHANNEL_UPDATE", louder)
	eventually(t, "a change", func() bool { return drain(session) })
	if got := session.Channel().Bitrate; got != 128_000 {
		t.Errorf("bitrate = %d, want 128000", got)
	}
}

// drain takes the change that waits, if any, and reports whether one did.
func drain(session voice.Session) bool {
	select {
	case <-session.Changes():
		return true
	default:
		return false
	}
}
