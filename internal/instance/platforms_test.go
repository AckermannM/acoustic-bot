package instance_test

import (
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// fluxerCfg is a Fluxer Instance's, on the same host as cfg.
var fluxerCfg = voice.Config{
	Platform:  voice.Fluxer,
	Identity:  "token-1",
	Address:   cfg.Address,
	Nickname:  "DJ Bot",
	ChannelID: "20",
}

func TestInstancesOfTwoVoicePlatformsRunSideBySide(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ts := &voicetest.Platform{Channels: channels}
		fluxer := &voicetest.Platform{Channels: []voice.Channel{{ID: "20", Name: "Stage", Path: "Stage"}}}
		m := instance.NewManager(instance.Options{
			Platforms: voice.Platforms{voice.TeamSpeak3: ts, voice.Fluxer: fluxer},
			Backoff:   backoff,
		})
		t.Cleanup(func() { m.Shutdown(t.Context()) })

		m.Connect(1, cfg)
		m.Connect(2, fluxerCfg)
		synctest.Wait()

		for id, want := range map[int64]string{1: "Music", 2: "Stage"} {
			if st := m.Status(id); st.State != instance.Connected || st.Channel == nil || st.Channel.Path != want {
				t.Errorf("Instance %d: status = %+v, want connected in %s", id, st, want)
			}
		}
		if len(ts.Live()) != 1 || ts.Live()[0].Config() != cfg {
			t.Errorf("TeamSpeak sessions = %v, want Instance 1's alone", ts.Live())
		}
		if len(fluxer.Live()) != 1 || fluxer.Live()[0].Config() != fluxerCfg {
			t.Errorf("Fluxer sessions = %v, want Instance 2's alone", fluxer.Live())
		}

		// A drop brings an Instance back on its own platform.
		fluxer.Live()[0].Drop(errors.New("gone"))
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(fluxer.Live()) != 1 || len(ts.Sessions()) != 1 {
			t.Errorf("after a drop on Fluxer: %d live there, %d sessions ever on TeamSpeak; want 1 and 1", len(fluxer.Live()), len(ts.Sessions()))
		}
	})
}

func TestOnlyTeamSpeaksAttemptsAreSpacedOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fluxer := &voicetest.Platform{Channels: channels}
		m := instance.NewManager(instance.Options{Platforms: voice.Platforms{voice.Fluxer: fluxer}, Backoff: backoff})
		t.Cleanup(func() { m.Shutdown(t.Context()) })

		m.Connect(1, fluxerCfg)
		m.Connect(2, fluxerCfg)
		synctest.Wait()

		if n := len(fluxer.Attempts()); n != 2 {
			t.Errorf("attempts at once = %d, want both", n)
		}
	})
}

func TestAnInstanceOnAVoicePlatformTheHostLacksGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)

		m.Connect(1, fluxerCfg)
		time.Sleep(time.Minute)
		synctest.Wait()

		if st := m.Status(1); st.State != instance.Disconnected || st.Error == "" {
			t.Errorf("status = %+v, want disconnected with the reason", st)
		}
		if n := len(p.Attempts()); n != 0 {
			t.Errorf("%d attempts went to another platform's adapter", n)
		}
	})
}

// bigFrames is an encoder whose every frame is larger than TeamSpeak takes.
type bigFrames struct{ audio.Encoder }

func (e bigFrames) ReadFrame() ([]byte, error) {
	f, err := e.Encoder.ReadFrame()
	if err != nil {
		return nil, err
	}
	return append(f, make([]byte, 600)...), nil
}

func TestLargeFramesAreDroppedOnlyWhereTheVoicePlatformHasALimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ts, fluxer := &voicetest.Platform{Channels: channels}, &voicetest.Platform{Channels: channels}
		m := instance.NewManager(instance.Options{
			Platforms:  voice.Platforms{voice.TeamSpeak3: ts, voice.Fluxer: fluxer},
			Backoff:    backoff,
			NewEncoder: func(int) (audio.Encoder, error) { return bigFrames{audiotest.NewEncoder()}, nil },
			Decode:     func(string, time.Duration) (io.ReadCloser, error) { return audiotest.Tone(50, 1000), nil },
		})
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		m.Connect(1, cfg)
		m.Connect(2, fluxerCfg)
		synctest.Wait()

		for id := range int64(2) {
			if err := m.Play(id+1, instance.Track{ID: 1, Title: "Loud"}); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()

		if n := len(ts.Live()[0].Audio()); n != 0 {
			t.Errorf("TeamSpeak got %d frames it would drop", n)
		}
		if n := len(fluxer.Live()[0].Audio()); n < 50 {
			t.Errorf("Fluxer got %d frames, want all 50", n)
		}
	})
}
