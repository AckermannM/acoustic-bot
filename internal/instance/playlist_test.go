package instance_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// played records the Track paths an Instance starts, in order.
type played struct {
	mu    sync.Mutex
	paths []string
}

func (p *played) decode(path string, _ time.Duration) (io.ReadCloser, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paths = append(p.paths, path)
	// One second of audio per Track.
	return audiotest.Tone(50, 100), nil
}

func (p *played) list() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.paths)
}

// newPlaylistManager returns a Manager whose Tracks each play for one
// second, recording what starts, with fallback as its idle and startup
// sources (nil for none).
func newPlaylistManager(t *testing.T, fallback func(ctx context.Context, id int64, startup bool) (instance.Source, error)) (*instance.Manager, *voicetest.Platform, *played) {
	t.Helper()
	p := &voicetest.Platform{Channels: channels}
	rec := &played{}
	m := instance.NewManager(instance.Options{
		Platforms:  voice.Platforms{voice.TeamSpeak3: p},
		Backoff:    backoff,
		NewEncoder: audiotest.NewEncoderFunc(),
		Decode:     rec.decode,
		Fallback:   fallback,
	})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p, rec
}

func playlist(id int64, name string, titles ...string) instance.Playlist {
	pl := instance.Playlist{ID: id, Name: name}
	for i, title := range titles {
		pl.Tracks = append(pl.Tracks, tr(int64(100+i), title))
	}
	return pl
}

// paths returns the audio paths of Tracks titled titles.
func paths(titles ...string) []string {
	out := []string{}
	for _, title := range titles {
		out = append(out, "/blobs/"+title)
	}
	return out
}

func TestAPlaylistPlaysInOrderAndTheQueueWinsInBetween(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.Connect(7, cfg)
		synctest.Wait()

		if err := m.PlayPlaylist(7, playlist(5, "Evening", "a", "b", "a")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		st := m.Status(7)
		if st.Playlist == nil || st.Playlist.ID != 5 || st.Playlist.Name != "Evening" || st.Playlist.Position != 1 || st.Playlist.Length != 3 {
			t.Fatalf("status playlist = %+v, want Evening at 1 of 3", st.Playlist)
		}
		mustEnqueue(t, m, 7, item(tr(9, "queued"), 0), false)

		time.Sleep(10 * time.Second)
		synctest.Wait()
		if got, want := rec.list(), paths("a", "queued", "b", "a"); !slices.Equal(got, want) {
			t.Errorf("played %v, want %v: the Queue first, then the Playlist where it left off", got, want)
		}
		if st := m.Status(7); st.Playing != nil || st.Playlist != nil {
			t.Errorf("after the Playlist: playing %+v, playlist %+v; want nothing", st.Playing, st.Playlist)
		}
	})
}

func TestRepeatPlaylistStartsItOverAfterTheLastTrack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.SetRepeat(7, store.RepeatPlaylist)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.PlayPlaylist(7, playlist(5, "Loop", "a", "b")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(4500 * time.Millisecond)
		synctest.Wait()
		if got, want := rec.list(), paths("a", "b", "a", "b", "a"); !slices.Equal(got, want) {
			t.Errorf("played %v, want %v", got, want)
		}
		if st := m.Status(7); st.Repeat != store.RepeatPlaylist || st.Playlist == nil || st.Playlist.Position != 1 {
			t.Errorf("status = repeat %q, playlist %+v; want repeat playlist at 1", st.Repeat, st.Playlist)
		}

		// Turned off, the Playlist ends after its last Track.
		m.SetRepeat(7, store.RepeatOff)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if got, want := rec.list(), paths("a", "b", "a", "b", "a", "b"); !slices.Equal(got, want) {
			t.Errorf("after repeat off: played %v, want %v", got, want)
		}
	})
}

func TestShufflePlaysEachTrackOnceInSomeOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.SetShuffle(7, true)
		m.Connect(7, cfg)
		synctest.Wait()
		titles := []string{"a", "b", "c", "d", "e", "f", "a"}
		if err := m.PlayPlaylist(7, playlist(5, "Mix", titles...)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Second)
		synctest.Wait()
		got := rec.list()
		slices.Sort(got)
		want := paths(titles...)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("played %v, want each Track once, %v", got, want)
		}
		if !m.Status(7).Shuffle {
			t.Error("status doesn't say shuffle")
		}
	})
}

func TestTurningShuffleOffGoesOnInOrderFromTheCurrentTrack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.PlayPlaylist(7, playlist(5, "Mix", "a", "b", "c", "d")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		m.SetShuffle(7, true)
		m.SetShuffle(7, false)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if got, want := rec.list(), paths("a", "b", "c", "d"); !slices.Equal(got, want) {
			t.Errorf("played %v, want %v", got, want)
		}
	})
}

func TestNextMovesOnInThePlaylistAndStopEndsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.PlayPlaylist(7, playlist(5, "Evening", "a", "b", "c")); err != nil {
			t.Fatal(err)
		}
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Playing == nil || st.Playing.Title != "b" || st.Playlist.Position != 2 {
			t.Fatalf("after next: playing %+v, playlist %+v; want b at 2", st.Playing, st.Playlist)
		}
		if err := m.Stop(7); err != nil {
			t.Fatal(err)
		}
		mustEnqueue(t, m, 7, item(tr(9, "queued"), 0), false)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if got, want := rec.list(), paths("a", "b", "queued"); !slices.Equal(got, want) {
			t.Errorf("played %v, want %v: stop ends the Playlist", got, want)
		}
		if st := m.Status(7); st.Playlist != nil {
			t.Errorf("playlist = %+v after stop, want none", st.Playlist)
		}
	})
}

func TestAnEmptyPlaylistIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlaylistManager(t, nil)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.PlayPlaylist(7, instance.Playlist{ID: 1, Name: "Empty"}); !errors.Is(err, instance.ErrEmptyPlaylist) {
			t.Errorf("PlayPlaylist = %v, want ErrEmptyPlaylist", err)
		}
	})
}

// sourcesOf is a Fallback with idle and startup sources.
func sourcesOf(idle, startup instance.Source) func(context.Context, int64, bool) (instance.Source, error) {
	return func(_ context.Context, _ int64, s bool) (instance.Source, error) {
		if s {
			return startup, nil
		}
		return idle, nil
	}
}

func TestTheIdleSourcePlaysWhenNothingIsLeftButNotAfterStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		idle := tr(50, "idle")
		m, _, rec := newPlaylistManager(t, sourcesOf(instance.Source{Track: &idle}, instance.Source{}))
		m.Connect(7, cfg)
		synctest.Wait()
		if got := rec.list(); len(got) != 0 {
			t.Fatalf("on connect without a startup source played %v, want the idle source only once nothing is left", got)
		}
		mustEnqueue(t, m, 7, item(tr(1, "a"), 0), false)
		time.Sleep(2500 * time.Millisecond)
		synctest.Wait()
		if got, want := rec.list(), paths("a", "idle", "idle"); !slices.Equal(got, want) {
			t.Errorf("played %v, want %v: the idle source plays again and again", got, want)
		}
		if err := m.Stop(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if got := rec.list(); len(got) != 3 || playing(m, 7) != 0 {
			t.Errorf("after stop: played %v, playing %d; want silence", got, playing(m, 7))
		}
	})
}

func TestTheStartupSourcePlaysWhenTheInstanceConnectsButNotAfterADrop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := playlist(5, "Morning", "a", "b")
		m, p, rec := newPlaylistManager(t, sourcesOf(instance.Source{}, instance.Source{Playlist: &start}))
		m.SetRepeat(7, store.RepeatPlaylist)
		m.Connect(7, cfg)
		synctest.Wait()
		if st := m.Status(7); st.Playlist == nil || st.Playlist.Name != "Morning" || playing(m, 7) != 100 {
			t.Fatalf("on connect: playing %d, playlist %+v; want Morning from its start", playing(m, 7), st.Playlist)
		}
		p.Live()[0].Drop(errors.New("connection timed out"))
		time.Sleep(time.Minute)
		synctest.Wait()
		// The Playlist went on after the drop instead of starting over.
		if st := m.Status(7); st.State != instance.Connected || st.Playlist == nil || len(rec.list()) < 3 {
			t.Errorf("after reconnecting: %+v, played %v", st, rec.list())
		}
		if got := rec.list(); got[0] != "/blobs/a" || got[1] != "/blobs/b" || got[2] != "/blobs/a" {
			t.Errorf("played %v, want the Playlist in order across the drop", got)
		}
	})
}

func TestAPlaylistStartedAtATrackPlaysFromThereToTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.PlayPlaylistAt(7, playlist(5, "Evening", "a", "b", "c", "d"), 2); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Playlist == nil || st.Playlist.Position != 3 {
			t.Fatalf("status playlist = %+v, want at 3", st.Playlist)
		}
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if got, want := rec.list(), paths("c", "d"); !slices.Equal(got, want) {
			t.Errorf("played %v, want %v", got, want)
		}
	})
}

func TestWithRepeatAPlaylistStartedAtATrackStartsOverAtItsFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.SetRepeat(7, store.RepeatPlaylist)
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.PlayPlaylistAt(7, playlist(5, "Loop", "a", "b", "c"), 1); err != nil {
			t.Fatal(err)
		}
		time.Sleep(4500 * time.Millisecond)
		synctest.Wait()
		if got, want := rec.list(), paths("b", "c", "a", "b", "c"); !slices.Equal(got, want) {
			t.Errorf("played %v, want %v", got, want)
		}
	})
}

func TestShuffledAPlaylistStartedAtATrackPlaysItFirstThenEveryOtherOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.SetShuffle(7, true)
		m.Connect(7, cfg)
		synctest.Wait()
		titles := []string{"a", "b", "c", "d", "e", "f", "a"}
		if err := m.PlayPlaylistAt(7, playlist(5, "Mix", titles...), 3); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Playlist == nil || st.Playlist.Position != 4 {
			t.Fatalf("status playlist = %+v, want at 4", st.Playlist)
		}
		time.Sleep(20 * time.Second)
		synctest.Wait()
		got := rec.list()
		if len(got) == 0 || got[0] != "/blobs/d" {
			t.Fatalf("played %v, want d first", got)
		}
		slices.Sort(got)
		want := paths(titles...)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("played %v, want each Track once, %v", got, want)
		}
	})
}

func TestShuffledWithRepeatAPlaylistStartedAtATrackStartsOverWithAWholeShuffle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.SetShuffle(7, true)
		m.SetRepeat(7, store.RepeatPlaylist)
		m.Connect(7, cfg)
		synctest.Wait()
		titles := []string{"a", "b", "c", "d", "e"}
		if err := m.PlayPlaylistAt(7, playlist(5, "Mix", titles...), 2); err != nil {
			t.Fatal(err)
		}
		time.Sleep(9500 * time.Millisecond)
		synctest.Wait()
		got := rec.list()
		if len(got) != 10 || got[0] != "/blobs/c" {
			t.Fatalf("played %v, want two rounds of 5, c first", got)
		}
		for round, r := range [][]string{got[:5], got[5:]} {
			r = slices.Clone(r)
			slices.Sort(r)
			if !slices.Equal(r, paths(titles...)) {
				t.Errorf("round %d played %v, want every Track once", round+1, r)
			}
		}
	})
}

func TestAPlaylistStartedAtATrackThatDoesNotStartGoesOnWithTheNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &played{}
		m := instance.NewManager(instance.Options{
			Platforms:  voice.Platforms{voice.TeamSpeak3: &voicetest.Platform{Channels: channels}},
			Backoff:    backoff,
			NewEncoder: audiotest.NewEncoderFunc(),
			Decode: func(path string, at time.Duration) (io.ReadCloser, error) {
				if path == "/blobs/broken" {
					return nil, errors.New("no such file")
				}
				return rec.decode(path, at)
			},
		})
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.PlayPlaylistAt(7, playlist(5, "Evening", "a", "broken", "c"), 1); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Playlist == nil || st.Playlist.Position != 3 {
			t.Fatalf("status playlist = %+v, want at 3", st.Playlist)
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if got, want := rec.list(), paths("c"); !slices.Equal(got, want) {
			t.Errorf("played %v, want %v", got, want)
		}
	})
}

func TestAPlaylistStartedOutsideItsTracksIsRefusedAndNothingChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, rec := newPlaylistManager(t, nil)
		m.Connect(7, cfg)
		synctest.Wait()
		for _, at := range []int{-1, 2} {
			if err := m.PlayPlaylistAt(7, playlist(5, "Evening", "a", "b"), at); err == nil {
				t.Errorf("PlayPlaylistAt(%d) = nil, want an error", at)
			}
		}
		synctest.Wait()
		if got := rec.list(); len(got) != 0 || m.Status(7).Playlist != nil {
			t.Errorf("played %v, playlist %+v; want nothing", got, m.Status(7).Playlist)
		}
	})
}
