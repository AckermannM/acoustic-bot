package fluxer_test

import (
	"context"
	"encoding/binary"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/instance"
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
		"the region changes":    func(s *fluxerfake.Server, _ voice.Session) error { s.ChangeRegion(); return nil },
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
			if got := len(s.Rooms()); got != 2 {
				t.Fatalf("the bot was in %d rooms, want 2", got)
			}
			checkAudio(t, latest(s), "new")
			if got := len(first.Audio()); got != before {
				t.Errorf("%d frames went to the old room after it was left", got-before)
			}
		})
	}
}

// An Instance's Track, whose frame i is at level i, reaches the channel once
// and in order, whatever happens to the room meanwhile.
func TestATrackGoesOnWhereItWasInTheNextRoom(t *testing.T) {
	for name, interrupt := range map[string]func(*fluxerfake.Server, *instance.Manager) error{
		"the bot moves": func(_ *fluxerfake.Server, m *instance.Manager) error {
			return m.Move(t.Context(), 1, "12", "")
		},
		"someone moves the bot": func(s *fluxerfake.Server, _ *instance.Manager) error { s.Drag("12"); return nil },
		"someone moves it twice": func(s *fluxerfake.Server, _ *instance.Manager) error {
			s.Drag("12")
			s.Drag("10")
			return nil
		},
		"the region changes": func(s *fluxerfake.Server, _ *instance.Manager) error { s.ChangeRegion(); return nil },
		"the connection breaks": func(s *fluxerfake.Server, _ *instance.Manager) error {
			latest(s).Lose("connection lost")
			return nil
		},
		"the room falters and Fluxer takes the bot out": func(s *fluxerfake.Server, _ *instance.Manager) error {
			latest(s).Falter()
			s.Kick()
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newServer(t)
			m := instance.NewManager(instance.Options{
				Platforms:  voice.Platforms{voice.Fluxer: s.Platform()},
				Backoff:    instance.Backoff{Initial: 10 * time.Millisecond, Max: time.Second, Factor: 2},
				NewEncoder: audiotest.NewEncoderFunc(),
				Decode:     func(string, time.Duration) (io.ReadCloser, error) { return audiotest.Ramp(3000), nil },
			})
			t.Cleanup(func() { m.Shutdown(context.Background()) })
			m.SetVolume(1, 100)
			m.Connect(1, config(s))
			eventually(t, "connected", func() bool { return m.Status(1).State == instance.Connected })
			if err := m.Play(1, instance.Track{ID: 1, Title: "A Minute", Duration: time.Minute}); err != nil {
				t.Fatal(err)
			}
			eventually(t, "music in the first room", func() bool { return len(latest(s).Audio()) > 10 })
			before := latest(s)
			if err := interrupt(s, m); err != nil {
				t.Fatal(err)
			}
			eventually(t, "music in the next room", func() bool { r := latest(s); return r != before && len(r.Audio()) > 10 })

			next := 0
			for _, r := range s.Rooms() {
				for _, f := range r.Audio() {
					if len(f) == 0 {
						continue // the end of the audio for now
					}
					if got := int(binary.LittleEndian.Uint16(f)); got != next {
						t.Fatalf("the room of channel %s got frame %d of the Track, want %d", r.Channel, got, next)
					}
					next++
				}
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
