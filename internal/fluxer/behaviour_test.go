package fluxer_test

import (
	"context"
	"encoding/binary"
	"io"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// connectInstance connects an Instance, ID 1, that behaves like b and plays a
// tone of level 1000 without end.
func connectInstance(t *testing.T, s *fluxerfake.Server, b instance.Behaviour) *instance.Manager {
	t.Helper()
	m := instance.NewManager(instance.Options{
		Platforms:  voice.Platforms{voice.Fluxer: s.Platform()},
		Backoff:    instance.Backoff{Initial: 10 * time.Millisecond, Max: time.Second, Factor: 2},
		NewEncoder: audiotest.NewEncoderFunc(),
		Decode:     func(string, time.Duration) (io.ReadCloser, error) { return audiotest.Tone(30_000, 1000), nil },
	})
	t.Cleanup(func() { m.Shutdown(context.Background()) })
	m.SetVolume(1, 100)
	m.SetBehaviour(1, b)
	m.Connect(1, config(s))
	eventually(t, "connected", func() bool { return m.Status(1).State == instance.Connected })
	if err := m.Play(1, instance.Track{ID: 1, Title: "Ten Minutes", Duration: 10 * time.Minute}); err != nil {
		t.Fatal(err)
	}
	return m
}

// level is that of the last frame the bot sent, -1 before the first.
func level(s *fluxerfake.Server) int {
	audio := latest(s).Audio()
	if len(audio) == 0 || len(audio[len(audio)-1]) == 0 {
		return -1
	}
	return int(binary.LittleEndian.Uint16(audio[len(audio)-1]))
}

func inChannel(m *instance.Manager, id string) func() bool {
	return func() bool {
		ch := m.Status(1).Channel
		return ch != nil && ch.ID == id
	}
}

func TestAnInstanceFollowsSomeoneOnFluxer(t *testing.T) {
	s := newServer(t)
	s.AddPerson("1", "501", "anna", "")
	s.EnterVoice("1", "10", "501", "phone")
	m := connectInstance(t, s, instance.Behaviour{TalkDuck: 50, Follow: "501"})
	eventually(t, "the Instance came to Anna", inChannel(m, "10"))
	s.EnterVoice("1", "12", "501", "phone")
	eventually(t, "the Instance followed Anna", inChannel(m, "12"))

	// She leaves voice and comes back elsewhere.
	s.LeaveVoice("501", "phone")
	s.EnterVoice("1", "11", "501", "phone")
	eventually(t, "the Instance followed Anna back", inChannel(m, "11"))
	eventually(t, "one place in voice", func() bool { o := s.Occupied(); return len(o) == 1 && o[0] == "11" })
}

func TestAnInstanceTurnsTheMusicDownWhileSomeoneTalksOnFluxer(t *testing.T) {
	s := newServer(t)
	s.AddPerson("1", "501", "anna", "")
	s.AddBot("1", "601", "jukebox")
	s.EnterVoice("1", "11", "501", "phone")
	s.EnterVoice("1", "11", "601", "bot")
	m := connectInstance(t, s, instance.Behaviour{TalkDuck: 50})
	eventually(t, "music", func() bool { return level(s) == 1000 })
	latest(s).Talk("501", "phone", true)
	// 50 % is 25 dB less.
	eventually(t, "ducked music", func() bool { return level(s) == 56 })
	latest(s).Talk("501", "phone", false)
	eventually(t, "music as before", func() bool { return level(s) == 1000 })

	// It is heard in the next room as well.
	if err := m.Move(t.Context(), 1, "12", ""); err != nil {
		t.Fatal(err)
	}
	s.EnterVoice("1", "12", "501", "phone")
	eventually(t, "music in the next room", func() bool { return level(s) == 1000 })
	latest(s).Talk("501", "phone", true)
	eventually(t, "ducked music in the next room", func() bool { return level(s) == 56 })
}

func TestAnInstanceAloneOnFluxerStopsUntilSomeoneComes(t *testing.T) {
	s := newServer(t)
	s.AddPerson("1", "501", "anna", "")
	s.AddBot("1", "601", "jukebox")
	s.EnterVoice("1", "11", "501", "phone")
	s.EnterVoice("1", "11", "601", "bot")
	m := connectInstance(t, s, instance.Behaviour{TalkDuck: 50, Alone: store.AloneStop})
	paused := func(want bool) func() bool {
		return func() bool { return m.Status(1).Paused == want }
	}
	eventually(t, "music", func() bool { return level(s) == 1000 })
	s.EnterVoice("1", "10", "501", "phone")
	eventually(t, "the Track is held with only a bot left", paused(true))
	s.EnterVoice("1", "11", "501", "phone")
	eventually(t, "the Track goes on", paused(false))
}

func TestAnInstanceComesBackToItsLastChannelOnFluxer(t *testing.T) {
	s := newServer(t)
	m := connectInstance(t, s, instance.Behaviour{TalkDuck: 50, RememberChannel: true})
	s.Drag("12")
	eventually(t, "dragged", inChannel(m, "12"))
	before := latest(s)
	before.Lose("connection lost")
	eventually(t, "connected again", func() bool {
		return latest(s) != before && m.Status(1).State == instance.Connected
	})
	if !inChannel(m, "12")() {
		t.Errorf("came back to %+v, want channel 12", m.Status(1).Channel)
	}
}
