package instance_test

import (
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

// newEncodingManager is a Manager on both Voice platforms whose Tracks are a
// minute of ramp. It returns the encoders as they are started.
func newEncodingManager(t *testing.T, chs []voice.Channel) (*instance.Manager, *voicetest.Platform, <-chan *audiotest.Encoder) {
	t.Helper()
	p := &voicetest.Platform{Channels: chs}
	encoders := make(chan *audiotest.Encoder, 8)
	m := instance.NewManager(instance.Options{
		Platforms: voice.Platforms{voice.TeamSpeak3: p, voice.Fluxer: p},
		Backoff:   backoff,
		NewEncoder: func(bitrate int) (audio.Encoder, error) {
			e := audiotest.NewEncoder()
			e.SetBitrate(bitrate)
			encoders <- e
			return e, nil
		},
		Decode: func(string, time.Duration) (io.ReadCloser, error) { return audiotest.Ramp(minute), nil },
	})
	m.SetVolume(1, 100)
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p, encoders
}

func TestTheMusicFollowsTheChannelsBitrateWithoutABreak(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, encoders := newEncodingManager(t, []voice.Channel{
			{ID: "20", Name: "Stage", Path: "Stage", Bitrate: 64_000},
			{ID: "21", Name: "Loud", Path: "Loud", Bitrate: 384_000},
		})
		m.Connect(1, fluxerCfg)
		synctest.Wait()
		if err := m.Play(1, aMinute); err != nil {
			t.Fatal(err)
		}
		enc := <-encoders
		check := func(when string, want int) {
			t.Helper()
			time.Sleep(time.Second)
			synctest.Wait()
			if got := enc.Bitrate(); got != want {
				t.Errorf("%s: bitrate = %d, want %d", when, got, want)
			}
		}
		check("in a channel at 64 kbit/s", 64_000)
		if err := m.Move(t.Context(), 1, "21", ""); err != nil {
			t.Fatal(err)
		}
		check("after a move to one at 384 kbit/s", 128_000)
		p.SetBitrate("21", 96_000)
		check("after the channel was set to 96 kbit/s", 96_000)
		p.Live()[0].Drag("20")
		check("after someone moved it back", 64_000)

		fs := p.Live()[0].Audio()
		if len(fs) < 190 {
			t.Fatalf("%d frames sent in 4 s", len(fs))
		}
		order := levels(p.Live()[0])
		for i, f := range fs {
			if got := int(order[i]); got != i {
				t.Fatalf("frame %d is frame %d of the Track", i, got)
			}
			if i > 0 && f.At.Sub(fs[i-1].At) != audio.FrameDuration {
				t.Fatalf("frame %d came %s after the one before", i, f.At.Sub(fs[i-1].At))
			}
		}
		if len(encoders) != 0 {
			t.Error("another encoder was started")
		}
	})
}

func TestTheBitrateFollowsAChannelThatChangedWhileDisconnected(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, encoders := newEncodingManager(t, []voice.Channel{{ID: "20", Name: "Stage", Path: "Stage", Bitrate: 64_000}})
		m.Connect(1, fluxerCfg)
		synctest.Wait()
		if err := m.Play(1, aMinute); err != nil {
			t.Fatal(err)
		}
		enc := <-encoders
		p.Live()[0].Drop(nil)
		synctest.Wait()
		p.SetBitrate("20", 32_000)
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := enc.Bitrate(); got != 32_000 {
			t.Errorf("bitrate = %d, want 32000", got)
		}
	})
}

func TestTeamSpeakStaysAt128(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, encoders := newEncodingManager(t, channels)
		m.Connect(1, cfg)
		synctest.Wait()
		if err := m.Play(1, aMinute); err != nil {
			t.Fatal(err)
		}
		enc := <-encoders
		if err := m.Move(t.Context(), 1, "3", ""); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := enc.Bitrate(); got != 128_000 {
			t.Errorf("bitrate = %d, want 128000", got)
		}
	})
}
