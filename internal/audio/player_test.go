package audio_test

import (
	"encoding/binary"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
)

func newPlayer(t *testing.T, enc audio.Encoder) *audio.Player {
	t.Helper()
	p := audio.NewPlayer(audio.PlayerOptions{Encoder: enc, Volume: 1})
	t.Cleanup(p.Close)
	return p
}

// level is the first sample of a fake frame: audiotest.Encoder keeps it.
func level(f audiotest.Frame) int16 {
	return int16(binary.LittleEndian.Uint16(f.Data))
}

// gaps returns the time between consecutive frames.
func gaps(fs []audiotest.Frame) map[time.Duration]int {
	out := map[time.Duration]int{}
	for i := 1; i < len(fs); i++ {
		out[fs[i].At.Sub(fs[i-1].At)]++
	}
	return out
}

func TestATrackIsSentAsFramesOnAFixed20msSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		enc := audiotest.NewEncoder()
		p := newPlayer(t, enc)
		sink := &audiotest.Sink{}
		p.Attach(sink)

		src := audiotest.Tone(500, 1000) // 10 s
		p.Play(src, "track")
		time.Sleep(time.Minute)
		synctest.Wait()

		fs := sink.Audio()
		if len(fs) < 500 {
			t.Fatalf("frames sent = %d, want at least 500", len(fs))
		}
		for i, f := range fs[:500] {
			if level(f) != 1000 {
				t.Fatalf("frame %d has level %d, want 1000", i, level(f))
			}
		}
		if g := gaps(fs); len(g) != 1 || g[audio.FrameDuration] != len(fs)-1 {
			t.Errorf("gaps between frames = %v, want all %s", g, audio.FrameDuration)
		}
		if !src.Closed() {
			t.Error("the finished source wasn't closed")
		}
		if got := p.Playing(); got != nil {
			t.Errorf("Playing() = %v after the end, want nil", got)
		}
		if !sink.Ended() {
			t.Error("no end-of-audio marker after the track")
		}
	})
}

func TestVolumeChangesDuringPlaybackWithoutAGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		enc := audiotest.NewEncoder()
		p := newPlayer(t, enc)
		sink := &audiotest.Sink{}
		p.Attach(sink)

		p.Play(audiotest.Tone(500, 1000), "track")
		time.Sleep(2 * time.Second)
		p.SetVolume(0.5)
		time.Sleep(time.Minute)
		synctest.Wait()

		fs := sink.Audio()
		if len(fs) < 500 {
			t.Fatalf("frames sent = %d, want at least 500", len(fs))
		}
		if g := gaps(fs); len(g) != 1 {
			t.Errorf("gaps between frames = %v, want all %s", g, audio.FrameDuration)
		}
		if l := level(fs[0]); l != 1000 {
			t.Errorf("first frame level = %d, want 1000", l)
		}
		if l := level(fs[499]); l != 500 {
			t.Errorf("last frame level = %d, want 500 at half volume", l)
		}
		if enc.Closed() {
			t.Error("the encoder was closed: a volume change must not restart it")
		}
	})
}

func TestPlaybackPausesWhileDetachedAndResumesWhereItWas(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		enc := audiotest.NewEncoder()
		p := newPlayer(t, enc)
		first := &audiotest.Sink{}
		p.Attach(first)
		p.Play(audiotest.Ramp(500), "track")

		time.Sleep(time.Second)
		p.Detach()
		synctest.Wait()
		sent := len(first.Audio())
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := len(first.Audio()); n != sent {
			t.Fatalf("frames sent while detached = %d, want none", n-sent)
		}
		if p.Playing() != "track" {
			t.Errorf("Playing() = %v while detached, want the track", p.Playing())
		}

		second := &audiotest.Sink{}
		p.Attach(second)
		time.Sleep(time.Minute)
		synctest.Wait()

		all := append(first.Audio(), second.Audio()...)
		for i := range 500 {
			if l := level(all[i]); l != int16(i) {
				t.Fatalf("frame %d has level %d, want %d: no frame lost or repeated", i, l, i)
			}
		}
		if g := gaps(second.Audio()); len(g) != 1 {
			t.Errorf("gaps after resuming = %v, want all %s", g, audio.FrameDuration)
		}
	})
}

// A Sink whose sends fail (the connection dropped but nobody noticed yet)
// holds playback instead of losing frames.
func TestFramesAreHeldWhileTheSinkFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPlayer(t, audiotest.NewEncoder())
		sink := &audiotest.Sink{}
		p.Attach(sink)
		p.Play(audiotest.Ramp(300), "track")

		time.Sleep(time.Second)
		sink.Fail(true)
		time.Sleep(5 * time.Second)
		sink.Fail(false)
		time.Sleep(time.Minute)
		synctest.Wait()

		fs := sink.Audio()
		for i := range 300 {
			if l := level(fs[i]); l != int16(i) {
				t.Fatalf("frame %d has level %d, want %d", i, l, i)
			}
		}
	})
}

func TestPlayReplacesTheCurrentSourceAndStopEndsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPlayer(t, audiotest.NewEncoder())
		sink := &audiotest.Sink{}
		p.Attach(sink)

		a := audiotest.Tone(500, 1000)
		p.Play(a, "a")
		time.Sleep(time.Second)
		b := audiotest.Tone(500, 2000)
		p.Play(b, "b")
		synctest.Wait()
		if !a.Closed() {
			t.Error("the replaced source wasn't closed")
		}
		if p.Playing() != "b" {
			t.Errorf("Playing() = %v, want b", p.Playing())
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if l := level(sink.Audio()[len(sink.Audio())-1]); l != 2000 {
			t.Errorf("level after Play(b) = %d, want 2000", l)
		}

		p.Stop()
		synctest.Wait()
		if !b.Closed() || p.Playing() != nil {
			t.Errorf("after Stop: closed = %v, Playing() = %v; want closed and nil", b.Closed(), p.Playing())
		}
		time.Sleep(time.Second)
		synctest.Wait()
		n := len(sink.Audio())
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(sink.Audio()) != n {
			t.Errorf("frames kept coming after Stop")
		}
	})
}
