package instance_test

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// Everything that plays is told apart by its level.
func TestAFluxerInstancePlaysAndIsControlledLikeAnyOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fluxer := &voicetest.Platform{Channels: channels}
		levelOf := map[string]int16{"/blobs/one": 100, "/blobs/two": 200, "/blobs/three": 300}
		m := instance.NewManager(instance.Options{
			Platforms:  voice.Platforms{voice.Fluxer: fluxer},
			Backoff:    backoff,
			NewEncoder: audiotest.NewEncoderFunc(),
			Decode: func(path string, from time.Duration) (io.ReadCloser, error) {
				if path == aMinute.Path {
					return audiotest.RampFrom(int(from.Seconds()*framesPerSecond), minute), nil
				}
				return audiotest.Tone(minute, levelOf[path]), nil
			},
			Stream: func(string) (io.ReadCloser, error) { return audiotest.Tone(minute, 400), nil },
			OpenStream: func(context.Context, instance.Track, time.Duration) (io.ReadCloser, error) {
				return audiotest.Tone(minute, 500), nil
			},
		})
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		m.SetVolume(1, 100)
		m.Connect(1, fluxerCfg)
		synctest.Wait()
		session := fluxer.Live()[0]
		// hears checks what the channel hears a second after a control.
		hears := func(what string, err error, want int16) {
			t.Helper()
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			got := levels(session)
			if len(got) == 0 || got[len(got)-1] != want {
				t.Errorf("%s: %d frames sent, want the last at level %d: %v", what, len(got), want, got[max(len(got)-3, 0):])
			}
		}

		hears("a Playlist", m.PlayPlaylist(1, playlist(5, "Mix", "one", "two")), 100)
		_, err := m.Enqueue(1, instance.QueueItem{Track: tr(103, "three")}, false)
		hears("a queued Track waits", err, 100)
		hears("skip to the Queue", m.Next(1), 300)
		hears("skip back to the Playlist", m.Next(1), 200)
		hears("previous", m.Previous(1, instance.Adder{}), 300)
		m.SetVolume(1, 0)
		hears("volume", nil, 0)
		m.SetVolume(1, 100)
		hears("a Station", m.Play(1, radio), 400)
		hears("a Stream", m.Play(1, stream("https://video.example.org/1", "Live")), 500)

		if err := m.Pause(1); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		sent := len(levels(session))
		time.Sleep(time.Second)
		synctest.Wait()
		if got := len(levels(session)); got != sent {
			t.Errorf("%d frames were sent while paused", got-sent)
		}
		hears("resume", m.Resume(1), 500)

		if err := m.Play(1, aMinute); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if err := m.SeekTo(1, 40*time.Second); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		got := levels(session)
		if last := got[len(got)-1]; last < 40*framesPerSecond || last > 41*framesPerSecond {
			t.Errorf("a second after a seek to 0:40, frame %d of the Track was sent", last)
		}
	})
}
