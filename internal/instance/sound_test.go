package instance_test

import (
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// byPath hands out a fresh audiotest source for each path it knows.
type byPath struct {
	mu   sync.Mutex
	srcs map[string]func() *audiotest.Source
	made map[string]*audiotest.Source
}

func (b *byPath) decode(path string, _ time.Duration) (io.ReadCloser, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	src := b.srcs[path]()
	b.made[path] = src
	return src, nil
}

func (b *byPath) get(path string) *audiotest.Source {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.made[path]
}

// newSoundManager is a Manager that decodes each path to its own source and
// counts the encoders it starts.
func newSoundManager(t *testing.T, srcs map[string]func() *audiotest.Source) (*instance.Manager, *voicetest.Platform, *byPath, *atomic.Int32) {
	t.Helper()
	p := &voicetest.Platform{Channels: channels}
	b := &byPath{srcs: srcs, made: map[string]*audiotest.Source{}}
	encoders := new(atomic.Int32)
	m := instance.NewManager(instance.Options{
		Platforms: voice.Platforms{voice.TeamSpeak3: p},
		Backoff:   backoff,
		NewEncoder: func(int) (audio.Encoder, error) {
			encoders.Add(1)
			return audiotest.NewEncoder(), nil
		},
		Decode: b.decode,
	})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p, b, encoders
}

var (
	airhorn = instance.Sound{ID: 3, Name: "Air horn", Path: "/blobs/horn"}
	rimshot = instance.Sound{ID: 4, Name: "Rimshot", Path: "/blobs/rim"}
)

// music is 30 s of music at level 1000, a 2 s air horn at level 300 and a
// 2 s rimshot at level 3000.
func music() map[string]func() *audiotest.Source {
	return map[string]func() *audiotest.Source{
		track.Path:   func() *audiotest.Source { return audiotest.Tone(30*framesPerSecond, 1000) },
		airhorn.Path: func() *audiotest.Source { return audiotest.Tone(2*framesPerSecond, 300) },
		rimshot.Path: func() *audiotest.Source { return audiotest.Tone(2*framesPerSecond, 3000) },
	}
}

func TestASoundPlaysOverTheMusicWhichDucksUntilItEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _, encoders := newSoundManager(t, music())
		m.SetVolume(7, 100)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 100, SoundDuck: 50})
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		if err := m.PlaySound(7, airhorn); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()

		got := levels(p.Live()[0])
		// The music at 50 % of 100 % is 1000 at −25 dB: 56; the air horn
		// adds its 300.
		if a, b, c := at(got, 3), at(got, 6), at(got, 10); a != 1000 || b != 356 || c != 1000 {
			t.Errorf("levels %d, %d, %d before, while and after the Sound; want 1000, 356, 1000", a, b, c)
		}
		if n := encoders.Load(); n != 1 {
			t.Errorf("%d encoders started, want the Sound to keep the one", n)
		}
	})
}

func TestTalkAndSoundDuckingMultiply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _, _ := newSoundManager(t, music())
		m.SetVolume(7, 100)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, SoundDuck: 50})
		p.Join(bob)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		p.Talk(bob.ID, true)
		time.Sleep(3 * time.Second)
		if err := m.PlaySound(7, airhorn); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()

		got := levels(p.Live()[0])
		// While Bob talks the music is at 50 %, 56; with the air horn too
		// at 25 %, 1000 at −37.5 dB: 13, plus the air horn's 300.
		if a, b, c := at(got, 4), at(got, 6), at(got, 10); a != 56 || b != 313 || c != 56 {
			t.Errorf("levels %d, %d, %d before, while and after the Sound; want 56, 313, 56", a, b, c)
		}
	})
}

func TestASoundPlaysAtTheInstanceVolumeTimesItsOwnWhateverTheTalk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _, _ := newSoundManager(t, music())
		m.SetVolume(7, 80)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, SoundDuck: 30})
		p.Join(bob)
		p.Talk(bob.ID, true)
		m.Connect(7, cfg)
		synctest.Wait()
		quiet := rimshot
		quiet.Volume = 50
		if err := m.PlaySound(7, quiet); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()

		got := levels(p.Live()[0])
		// 50 % of 80 % is 40 %, −30 dB: 3000 is 95. Talk ducking would
		// make it 30.
		if len(got) < framesPerSecond || at(got, 1) != 95 {
			t.Errorf("levels %v, want the rimshot at 95", got)
		}
	})
}

func TestANewSoundCutsOffTheOnePlaying(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, b, _ := newSoundManager(t, music())
		m.SetVolume(7, 100)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 100, SoundDuck: 50})
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		if err := m.PlaySound(7, airhorn); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if err := m.PlaySound(7, rimshot); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()

		got := levels(p.Live()[0])
		// The ducked music's 56 under the air horn's 300, then under the
		// rimshot's 3000 alone, then the music back at 1000.
		if a, b, c := at(got, 5.5), at(got, 7), at(got, 10); a != 356 || b != 3056 || c != 1000 {
			t.Errorf("levels %d, %d, %d under the air horn, the rimshot and after; want 356, 3056, 1000", a, b, c)
		}
		if !b.get(airhorn.Path).Closed() {
			t.Error("the air horn wasn't closed when the rimshot cut it off")
		}
	})
}

func TestASoundPlaysOverPausedMusicWhichStaysPausedWhereItWas(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srcs := music()
		// The music's levels are its frames' numbers; the air horn is
		// below 0, to tell the two apart.
		srcs[track.Path] = func() *audiotest.Source { return audiotest.Ramp(10 * framesPerSecond) }
		srcs[airhorn.Path] = func() *audiotest.Source { return audiotest.Tone(2*framesPerSecond, -300) }
		m, p, _, _ := newSoundManager(t, srcs)
		m.SetVolume(7, 100)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 100, SoundDuck: 50})
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		if err := m.Pause(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		sess := p.Live()[0]
		held, before := len(sess.Audio()), m.Status(7)

		if err := m.PlaySound(7, airhorn); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		after := m.Status(7)
		if !after.Paused || after.Playing == nil || after.Position != before.Position {
			t.Errorf("status after the Sound = %+v, want the music still paused at %d ms", after, before.Position)
		}
		got := levels(sess)[held:]
		if len(got) < 2*framesPerSecond || got[0] != -300 || got[2*framesPerSecond-1] != -300 {
			t.Errorf("the Voice server got %v over the paused music, want the air horn's 2 s at −300", got)
		}

		if err := m.Resume(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		var music []int16
		for _, l := range levels(sess) {
			if l > 0 {
				music = append(music, l)
			}
		}
		for i := 1; i < len(music); i++ {
			if music[i] != music[i-1]+1 {
				t.Fatalf("the music went %d, %d: it resumes where it paused", music[i-1], music[i])
			}
		}
		if n := len(music); n != 10*framesPerSecond-1 {
			t.Errorf("%d frames of the music sent, want all %d but the silent first", n, 10*framesPerSecond-1)
		}
	})
}

func TestTheMusicPositionIsTheSameAfterASound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _, _ := newSoundManager(t, music())
		m.Connect(7, cfg)
		synctest.Wait()
		long := track
		long.Duration = 30 * time.Second
		if err := m.Play(7, long); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		if err := m.PlaySound(7, airhorn); err != nil {
			t.Fatal(err)
		}
		time.Sleep(8 * time.Second)
		if got := position(m.Status(7)); !near(got, 10*time.Second) {
			t.Errorf("position 10 s in, after a Sound: %v, want 10s", got)
		}
	})
}

func TestASoundIsRefusedWhileTheInstanceIsntConnected(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, b, encoders := newSoundManager(t, music())
		if err := m.PlaySound(7, airhorn); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("PlaySound before connecting = %v, want ErrNotConnected", err)
		}
		m.Connect(7, cfg)
		synctest.Wait()
		p.Live()[0].Drop(errors.New("connection timed out"))
		synctest.Wait()
		if err := m.PlaySound(7, airhorn); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("PlaySound while reconnecting = %v, want ErrNotConnected", err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if b.get(airhorn.Path) != nil || encoders.Load() != 0 {
			t.Error("a refused Sound was decoded or started the audio pipeline")
		}
		if got := p.Live()[0].Audio(); len(got) != 0 {
			t.Errorf("the Voice server got %d frames, want none", len(got))
		}
	})
}
