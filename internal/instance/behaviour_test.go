package instance_test

import (
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// framesPerSecond is how many 20 ms frames a second of audio has.
const framesPerSecond = 50

// bob is someone on the Voice server, in Music with the Instance.
var bob = voice.Client{ID: "11", UID: "uid-bob", Nickname: "Bob", ChannelID: "2"}

// newBehavingManager is newPlayingManager whose encoders are counted.
func newBehavingManager(t *testing.T, src func() *audiotest.Source) (*instance.Manager, *voicetest.Platform, *atomic.Int32) {
	t.Helper()
	p := &voicetest.Platform{Channels: channels}
	s := &sources{made: map[string]*audiotest.Source{}, new: src}
	encoders := new(atomic.Int32)
	m := instance.NewManager(instance.Options{
		Platforms: voice.Platforms{voice.TeamSpeak3: p},
		Backoff:   backoff,
		NewEncoder: func(int) (audio.Encoder, error) {
			encoders.Add(1)
			return audiotest.NewEncoder(), nil
		},
		Decode: s.decode,
	})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p, encoders
}

// at returns the level of the frame sent second s into the audio.
func at(levels []int16, s float64) int16 {
	return levels[int(s*framesPerSecond)]
}

func TestMusicDucksWhileOthersTalkInTheChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, encoders := newBehavingManager(t, func() *audiotest.Source { return audiotest.Tone(30*framesPerSecond, 1000) })
		m.SetVolume(7, 100)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50})
		p.Join(bob)
		p.Join(voice.Client{ID: "12", UID: "uid-carol", Nickname: "Carol", ChannelID: "3"})
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}

		time.Sleep(5 * time.Second)
		p.Talk("12", true) // in another channel: no ducking
		time.Sleep(5 * time.Second)
		p.Talk("11", true)
		time.Sleep(5 * time.Second)
		p.Talk("11", false)
		time.Sleep(time.Minute)
		synctest.Wait()

		got := levels(p.Live()[0])
		// 1000 at 50 % of 100 % is 1000 at −25 dB: 56.
		if a, b, c := at(got, 8), at(got, 13), at(got, 25); a != 1000 || b != 56 || c != 1000 {
			t.Errorf("levels %d, %d, %d before, while and after Bob talks; want 1000, 56, 1000", a, b, c)
		}
		if n := encoders.Load(); n != 1 {
			t.Errorf("%d encoders started, want ducking to keep the one", n)
		}
	})
}

func TestAloneInItsChannelTheInstanceMutesUntilSomeoneJoins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newBehavingManager(t, func() *audiotest.Source { return audiotest.Tone(30*framesPerSecond, 1000) })
		m.SetVolume(7, 100)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, Alone: store.AloneMute})
		p.Join(bob)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}

		time.Sleep(5 * time.Second)
		p.Leave(bob.ID)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if st := m.Status(7); st.Playing == nil || st.Paused {
			t.Errorf("status while alone = %+v, want the Track playing on, muted", st)
		}
		p.Join(bob)
		time.Sleep(time.Minute)
		synctest.Wait()

		got := levels(p.Live()[0])
		if a, b, c := at(got, 3), at(got, 8), at(got, 13); a != 1000 || b != 0 || c != 1000 {
			t.Errorf("levels %d, %d, %d before, while and after it is alone; want 1000, 0, 1000", a, b, c)
		}
	})
}

func TestAloneInItsChannelTheInstanceStopsAndResumesTheTrackWhereItWas(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newBehavingManager(t, func() *audiotest.Source { return audiotest.Ramp(20 * framesPerSecond) })
		m.SetVolume(7, 100)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, Alone: store.AloneStop})
		p.Join(bob)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}

		time.Sleep(5 * time.Second)
		p.Leave(bob.ID)
		time.Sleep(time.Second)
		synctest.Wait()
		s := p.Live()[0]
		held := len(s.Audio())
		time.Sleep(time.Minute)
		synctest.Wait()
		if st := m.Status(7); st.Playing == nil || st.Playing.ID != track.ID || !st.Paused {
			t.Errorf("status while alone = %+v, want the Track held", st)
		}
		if n := len(s.Audio()); n != held {
			t.Errorf("%d frames sent in a minute alone, want none", n-held)
		}

		p.Join(bob)
		time.Sleep(time.Minute)
		synctest.Wait()
		got := levels(s)
		if len(got) < 20*framesPerSecond {
			t.Fatalf("%d frames sent in all, want the Track's %d", len(got), 20*framesPerSecond)
		}
		for i := range 20 * framesPerSecond {
			if got[i] != int16(i) {
				t.Fatalf("frame %d has level %d, want %d: the Track resumes where it stopped", i, got[i], i)
			}
		}
	})
}

// Two Instances in one channel must not keep each other playing, nor turn
// each other down.
func TestAnotherBotIsNeitherCompanyNorTalk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newBehavingManager(t, func() *audiotest.Source { return audiotest.Tone(60*framesPerSecond, 1000) })
		m.SetVolume(7, 100)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, Alone: store.AloneMute})
		p.Join(voice.Client{ID: "20", UID: "uid-bot", Nickname: "Other Bot", ChannelID: "2", Bot: true})
		p.Join(bob)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		p.Talk("20", true)
		time.Sleep(5 * time.Second)
		p.Leave(bob.ID)
		time.Sleep(5 * time.Second)
		p.Join(bob)
		time.Sleep(time.Minute)
		synctest.Wait()

		got := levels(p.Live()[0])
		if a, b, c := at(got, 8), at(got, 13), at(got, 18); a != 1000 || b != 0 || c != 1000 {
			t.Errorf("levels %d, %d, %d while the bot plays, once Bob left it alone with the bot, and with Bob back; want 1000, 0, 1000", a, b, c)
		}
	})
}

func TestSomeoneJoiningDoesntResumeATrackAUserPaused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newBehavingManager(t, func() *audiotest.Source { return audiotest.Ramp(20 * framesPerSecond) })
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, Alone: store.AloneStop})
		p.Join(bob)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Play(7, track); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if err := m.Pause(7); err != nil {
			t.Fatal(err)
		}
		p.Leave(bob.ID)
		time.Sleep(time.Second)
		p.Join(bob)
		time.Sleep(time.Second)
		synctest.Wait()
		if st := m.Status(7); !st.Paused {
			t.Errorf("status = %+v, want the Track still paused", st)
		}
	})
}

func TestFollowMeMovesTheInstanceToWhereverItsClientGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, Follow: bob.UID})
		inLounge := bob
		inLounge.ChannelID = "3"
		p.Join(inLounge)
		p.Join(voice.Client{ID: "12", UID: "uid-carol", Nickname: "Carol", ChannelID: "2"})
		m.Connect(7, cfg)
		synctest.Wait()
		if st := m.Status(7); st.Channel == nil || st.Channel.ID != "3" {
			t.Fatalf("status = %+v, want it in Lounge with Bob", st)
		}

		p.MoveClient("12", "1") // not the client it follows
		synctest.Wait()
		p.MoveClient(bob.ID, "1")
		synctest.Wait()
		if st := m.Status(7); st.Channel == nil || st.Channel.ID != "1" {
			t.Errorf("status = %+v, want it moved after Bob", st)
		}
		if moves := p.Live()[0].Moves(); len(moves) != 2 {
			t.Errorf("moves = %v, want one per move of Bob's", moves)
		}
	})
}

func TestFollowMeTriesAChannelItCantEnterOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &voicetest.Platform{Channels: channels, LockedChannels: map[string]string{"3": "secret"}}
		m := instance.NewManager(instance.Options{Platforms: voice.Platforms{voice.TeamSpeak3: p}, Backoff: backoff})
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, Follow: bob.UID})
		p.Join(bob)
		m.Connect(7, cfg)
		synctest.Wait()

		p.MoveClient(bob.ID, "3")
		synctest.Wait()
		p.Talk(bob.ID, true)
		synctest.Wait()
		if st := m.Status(7); st.Channel == nil || st.Channel.ID != "2" {
			t.Errorf("status = %+v, want it left in Music", st)
		}
		if moves := p.Live()[0].Moves(); len(moves) != 1 {
			t.Errorf("moves tried = %v, want the one, not again on every change", moves)
		}
	})
}

func TestAMovedInstanceRemembersItsChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{Channel: "Music", ChannelPassword: "old"})
		m, p := newManagerWithLibrary(t, l)
		m.SetBehaviour(l.in.ID, instance.Behaviour{TalkDuck: 50, RememberChannel: true})
		m.Connect(l.in.ID, cfg)
		synctest.Wait()

		p.Live()[0].Drag("3")
		synctest.Wait()
		in, err := l.db.Instance(t.Context(), l.in.ID)
		if err != nil {
			t.Fatal(err)
		}
		if set := in.Settings; set.Channel != "" || set.ChannelID != "3" || set.ChannelPassword != "" {
			t.Errorf("channel = %q, ID %q, password %q; want Lounge by its ID", set.Channel, set.ChannelID, set.ChannelPassword)
		}

		if err := m.Move(t.Context(), l.in.ID, "1", "spacer-secret"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		in, _ = l.db.Instance(t.Context(), l.in.ID)
		if set := in.Settings; set.ChannelID != "1" || set.ChannelPassword != "spacer-secret" {
			t.Errorf("channel ID %q, password %q; want the channel it was moved to, with its password", set.ChannelID, set.ChannelPassword)
		}

		p.Live()[0].Drop(errors.New("connection timed out"))
		time.Sleep(time.Minute)
		synctest.Wait()
		if c := p.Live()[0].Config(); c.ChannelID != "1" || c.ChannelPassword != "spacer-secret" {
			t.Errorf("reconnected to channel %q with password %q, want the remembered one", c.ChannelID, c.ChannelPassword)
		}
	})
}

// Someone else can put a Fluxer bot in a channel it can't join by itself.
// Remembering that one would leave the Instance nowhere to come back to.
func TestAChannelTheInstanceCantJoinIsntRemembered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{Channel: "Music"})
		m, p := newManagerWithLibrary(t, l)
		p.Channels = append(slices.Clone(channels), voice.Channel{ID: "4", Name: "Staff", Path: "Staff", Unavailable: "it may not join"})
		m.SetBehaviour(l.in.ID, instance.Behaviour{TalkDuck: 50, RememberChannel: true})
		m.Connect(l.in.ID, cfg)
		synctest.Wait()

		p.Live()[0].Drag("3")
		synctest.Wait()
		p.Live()[0].Drag("4")
		synctest.Wait()
		in, err := l.db.Instance(t.Context(), l.in.ID)
		if err != nil {
			t.Fatal(err)
		}
		if set := in.Settings; set.ChannelID != "3" {
			t.Errorf("channel ID = %q, want 3, the last one it can join", set.ChannelID)
		}
	})
}

func TestWithoutRememberAMoveLeavesTheChannelSetting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{Channel: "Music"})
		m, p := newManagerWithLibrary(t, l)
		m.SetBehaviour(l.in.ID, instance.Behaviour{TalkDuck: 50})
		m.Connect(l.in.ID, cfg)
		synctest.Wait()

		p.Live()[0].Drag("3")
		synctest.Wait()
		in, err := l.db.Instance(t.Context(), l.in.ID)
		if err != nil {
			t.Fatal(err)
		}
		if set := in.Settings; set.Channel != "Music" || set.ChannelID != "" {
			t.Errorf("channel = %q, ID %q; want Music as it was", set.Channel, set.ChannelID)
		}
	})
}

var errKicked = fmt.Errorf("removed: %w", voice.ErrKicked)

func TestAKickedInstanceReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, ReturnAfterKick: true})
		m.Connect(7, cfg)
		synctest.Wait()

		p.Live()[0].Drop(errKicked)
		synctest.Wait()
		if st := m.Status(7); st.State != instance.Reconnecting || st.Error != errKicked.Error() {
			t.Errorf("status after the kick = %+v, want reconnecting", st)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if st := m.Status(7); st.State != instance.Connected {
			t.Errorf("status = %+v, want connected again", st)
		}

		// A second kick, later, gets its own 10 retries.
		refuseFirst(p, 9, errClones)
		p.Live()[0].Drop(errKicked)
		time.Sleep(time.Hour)
		synctest.Wait()
		if st := m.Status(7); st.State != instance.Connected {
			t.Errorf("status = %+v, want connected after 9 failed retries", st)
		}
	})
}

func TestAKickedInstanceGivesUpAfter10Retries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &voicetest.Platform{Channels: channels}
		var gaveUp []error
		m := instance.NewManager(instance.Options{
			Platforms: voice.Platforms{voice.TeamSpeak3: p},
			Backoff:   backoff,
			OnGiveUp:  func(_ int64, err error) { gaveUp = append(gaveUp, err) },
		})
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, ReturnAfterKick: true})
		m.Connect(7, cfg)
		synctest.Wait()

		refuseFirst(p, 100, errClones)
		p.Live()[0].Drop(errKicked)
		time.Sleep(24 * time.Hour)
		synctest.Wait()

		if n := len(p.Attempts()); n != 1+10 {
			t.Errorf("attempts = %d, want the first and 10 retries", n)
		}
		if st := m.Status(7); st.State != instance.Disconnected || st.Error == "" {
			t.Errorf("status = %+v, want disconnected with why", st)
		}
		if len(gaveUp) != 1 {
			t.Errorf("OnGiveUp called with %v, want once", gaveUp)
		}
	})
}

func TestAKickedInstanceDoesntRetryABan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		m.SetBehaviour(7, instance.Behaviour{TalkDuck: 50, ReturnAfterKick: true})
		m.Connect(7, cfg)
		synctest.Wait()

		refuseFirst(p, 100, fmt.Errorf("connection failed (3329): %w", voice.ErrBanned))
		p.Live()[0].Drop(errKicked)
		time.Sleep(time.Hour)
		synctest.Wait()
		if n := len(p.Attempts()); n != 2 {
			t.Errorf("attempts = %d, want one retry, then none after the ban", n)
		}
		if st := m.Status(7); st.State != instance.Disconnected {
			t.Errorf("status = %+v, want disconnected", st)
		}
	})
}

func TestJoinMovesTheInstanceToTheCallersChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		inLounge := bob
		inLounge.ChannelID = "3"
		p.Join(inLounge)
		if err := m.Join(t.Context(), 7, bob.ID); !errors.Is(err, instance.ErrNotConnected) {
			t.Errorf("Join while disconnected = %v, want ErrNotConnected", err)
		}
		m.Connect(7, cfg)
		synctest.Wait()

		if err := m.Join(t.Context(), 7, bob.ID); err != nil {
			t.Fatal(err)
		}
		if st := m.Status(7); st.Channel == nil || st.Channel.ID != "3" {
			t.Errorf("status = %+v, want it in Lounge with Bob", st)
		}
		if err := m.Join(t.Context(), 7, "99"); !errors.Is(err, instance.ErrNoSuchClient) {
			t.Errorf("Join for someone not on the server = %v, want ErrNoSuchClient", err)
		}
	})
}
