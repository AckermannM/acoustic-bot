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

// An Instance's Track reaches the channel once and in order, whatever happens to the room meanwhile.
func TestATrackGoesOnWhereItWasInTheNextRoom(t *testing.T) {
	for name, c := range map[string]struct {
		interrupt func(*fluxerfake.Server, *instance.Manager) error
		// to is the channel the bot is in afterwards.
		to string
	}{
		"the bot moves": {func(_ *fluxerfake.Server, m *instance.Manager) error {
			return m.Move(t.Context(), 1, "12", "")
		}, "12"},
		"someone moves the bot": {func(s *fluxerfake.Server, _ *instance.Manager) error { s.Drag("12"); return nil }, "12"},
		"someone moves it twice": {func(s *fluxerfake.Server, _ *instance.Manager) error {
			s.Drag("12")
			s.Drag("10")
			return nil
		}, "10"},
		"the region changes": {func(s *fluxerfake.Server, _ *instance.Manager) error { s.ChangeRegion(); return nil }, "11"},
		"the connection breaks": {func(s *fluxerfake.Server, _ *instance.Manager) error {
			latest(s).Lose("connection lost")
			return nil
		}, "11"},
		"the room falters and Fluxer takes the bot out": {func(s *fluxerfake.Server, _ *instance.Manager) error {
			latest(s).Falter()
			s.Kick()
			return nil
		}, "11"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newServer(t)
			m := playing(t, s)
			before := latest(s)
			if err := c.interrupt(s, m); err != nil {
				t.Fatal(err)
			}
			eventually(t, "music in the next room", func() bool { return hearsMusic(s, c.to, before) })
			checkOrder(t, s)
		})
	}
}

// After two quick moves by someone else, the rooms may be joined in either
// order. Only the last one is the bot's.
func TestMusicGoesToTheLastOfTwoQuickMoves(t *testing.T) {
	for name, late := range map[string]string{"the first room is late": "12", "the last room is late": "10"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newServer(t)
			release := s.HoldRooms(late)
			defer release()
			m := playing(t, s)
			before := latest(s)
			s.Drag("12")
			s.Drag("10")
			if late == "12" {
				eventually(t, "music in 10", func() bool { return hearsMusic(s, "10", before) })
			}
			release()
			eventually(t, "music in 10", func() bool { return hearsMusic(s, "10", before) })
			if late == "12" {
				eventually(t, "the late room is left again", func() bool { r := latest(s); return r.Channel == "12" && r.Left() })
			}
			eventually(t, "the bot is shown in 10 alone", func() bool {
				ch := m.Status(1).Channel
				return ch != nil && ch.ID == "10" && slices.Equal(s.Occupied(), []string{"10"})
			})

			// It isn't stuck there.
			before = latest(s)
			if err := m.Move(t.Context(), 1, "11", ""); err != nil {
				t.Fatal(err)
			}
			eventually(t, "music in 11", func() bool { return hearsMusic(s, "11", before) })
			checkOrder(t, s)
		})
	}
}

// playing connects an Instance, ID 1, that plays a Track whose frame i is at
// level i, and waits until the channel hears it.
func playing(t *testing.T, s *fluxerfake.Server) *instance.Manager {
	t.Helper()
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
	return m
}

// hearsMusic reports whether music arrives in a room of the channel that the
// bot joined after the room before, and is still in.
func hearsMusic(s *fluxerfake.Server, channel string, before *fluxerfake.Room) bool {
	rooms := s.Rooms()
	rooms = rooms[slices.Index(rooms, before)+1:]
	return slices.ContainsFunc(rooms, func(r *fluxerfake.Room) bool {
		return r.Channel == channel && !r.Left() && len(r.Audio()) > 10
	})
}

// checkOrder checks that every frame of the Track played by playing arrived
// once and in order, whichever room it went to.
func checkOrder(t *testing.T, s *fluxerfake.Server) {
	t.Helper()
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
