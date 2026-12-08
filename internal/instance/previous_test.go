package instance_test

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestPreviousEarlyInATrackPlaysTheOneBeforeAndQueuesTheCurrentAtOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "a"), 10), false)
		mustEnqueue(t, m, 7, item(tr(2, "b"), 20), false)
		mustEnqueue(t, m, 7, item(tr(3, "c"), 30), false)
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)

		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := playing(m, 7); got != 1 {
			t.Errorf("after previous: playing %d, want the Track before, 1", got)
		}
		q := m.Status(7).Queue
		if !equal(queued(m, 7), []int64{2, 3}) {
			t.Fatalf("queue = %v, want [2 3]: the current Track back at position 1", queued(m, 7))
		}
		if q[0].AddedBy != 20 {
			t.Errorf("the returned item = %+v, want it still added by 20", q[0])
		}
	})
}

func TestPreviousLaterInATrackStartsItAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, s := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "a"), 0), false)
		mustEnqueue(t, m, 7, item(tr(2, "b"), 0), false)
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(4 * time.Second)
		first := s.get("/blobs/b")

		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := playing(m, 7); got != 2 || !near(position(m.Status(7)), 0) {
			t.Errorf("after previous 4 s in: playing %d at %v, want 2 from the start", got, position(m.Status(7)))
		}
		if !first.Closed() || s.get("/blobs/b") == first {
			t.Error("the Track plays on from its first decoder, want it started again")
		}
		if q := queued(m, 7); len(q) != 0 {
			t.Errorf("queue = %v, want it empty", q)
		}

		// Early in it again, previous goes back past it to the first.
		time.Sleep(time.Second)
		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got, q := playing(m, 7), queued(m, 7); got != 1 || !equal(q, []int64{2}) {
			t.Errorf("then previous early: playing %d, queue %v; want 1, [2]", got, q)
		}
	})
}

func TestPreviousAfterSeekingPastTheFirst3sStartsTheTrackAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "a"), 0), false)
		mustEnqueue(t, m, 7, item(tr(2, "b"), 0), false)
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if err := m.SeekTo(7, 30*time.Second); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()

		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := playing(m, 7); got != 2 || !near(position(m.Status(7)), 0) {
			t.Errorf("after previous 30 s in: playing %d at %v, want 2 from the start", got, position(m.Status(7)))
		}
		if q := queued(m, 7); len(q) != 0 {
			t.Errorf("queue = %v, want it empty", q)
		}
	})
}

func TestPreviousWithNoHistoryStartsTheTrackAgainOrHasNothingToGoBackTo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, s := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); !errors.Is(err, instance.ErrNothingBefore) {
			t.Errorf("previous on an idle Instance = %v, want ErrNothingBefore", err)
		}

		mustEnqueue(t, m, 7, item(tr(1, "a"), 0), false)
		time.Sleep(time.Second)
		first := s.get("/blobs/a")
		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := playing(m, 7); got != 1 || !first.Closed() || !near(position(m.Status(7)), 0) {
			t.Errorf("previous with no history: playing %d at %v, want 1 started again", got, position(m.Status(7)))
		}
		if q := queued(m, 7); len(q) != 0 {
			t.Errorf("queue = %v, want it empty", q)
		}
	})
}

func TestPreviousReachesThe20LatestTracksFromAnySource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		// 1 from a Playlist, 2 to 24 played now, then 25 from the Queue.
		if err := m.PlayPlaylist(7, instance.Playlist{ID: 5, Name: "P", Tracks: []instance.Track{tr(1, "p")}}); err != nil {
			t.Fatal(err)
		}
		for id := int64(2); id <= 24; id++ {
			if err := m.Play(7, tr(id, "x")); err != nil {
				t.Fatal(err)
			}
		}
		mustEnqueue(t, m, 7, item(tr(25, "q"), 0), true)
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}

		var back []int64
		for {
			err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"})
			if err != nil {
				t.Fatal(err)
			}
			got := playing(m, 7)
			if len(back) > 0 && got == back[len(back)-1] {
				break // no history left: it started again
			}
			back = append(back, got)
		}
		if want := []int64{24, 23, 22, 21, 20, 19, 18, 17, 16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6}; !equal(back, want) {
			t.Errorf("went back through %v, want %v: the 19 before 25", back, want)
		}
		q := m.Status(7).Queue
		if len(q) != 19 || q[0].Track.ID != 7 || q[18].Track.ID != 25 {
			t.Fatalf("queue = %v, want 7 to 25", queued(m, 7))
		}
		if q[0].AddedBy != 99 || q[0].By != "dj" {
			t.Errorf("a played-now Track back in the Queue = %+v, want it added by whoever pressed previous", q[0])
		}
	})
}

func TestPreviousReachesAPlaylistTrack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		if err := m.PlayPlaylist(7, instance.Playlist{ID: 5, Name: "P", Tracks: []instance.Track{tr(1, "a"), tr(2, "b")}}); err != nil {
			t.Fatal(err)
		}
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
			t.Fatal(err)
		}
		if got, q := playing(m, 7), queued(m, 7); got != 1 || !equal(q, []int64{2}) {
			t.Errorf("playing %d, queue %v; want 1, [2]", got, q)
		}
	})
}

func TestATrackStartedByPreviousIsCountedAndAnnounced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInChat: true})
		m, p := newManagerWithLibrary(t, l)
		m.Connect(l.in.ID, cfg)
		synctest.Wait()
		s := p.Live()[0]
		for _, x := range l.tracks {
			if err := m.Play(l.in.ID, x); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}

		if err := m.Previous(l.in.ID, instance.Adder{By: "Stranger"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if said := s.Said(); len(said) != 3 || said[2] != "Now playing: New Order – Blue Monday" {
			t.Errorf("said %q, want the Track previous started announced", said)
		}
		if n := l.playCount(t, 0); n != 2 {
			t.Errorf("play count = %d, want 2", n)
		}
	})
}

func TestThePlayHistoryLastsThroughReconnectsButNotADisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		for _, x := range []instance.Track{tr(1, "a"), tr(2, "b")} {
			if err := m.Play(7, x); err != nil {
				t.Fatal(err)
			}
		}
		p.Live()[0].Drop(errors.New("connection timed out"))
		time.Sleep(3 * time.Second) // back after 2 s, the position held meanwhile
		synctest.Wait()
		if err := m.Previous(7, instance.Adder{By: "dj"}); err != nil {
			t.Fatal(err)
		}
		if got := playing(m, 7); got != 1 {
			t.Errorf("previous after a reconnect: playing %d, want 1", got)
		}

		if err := m.Disconnect(t.Context(), 7); err != nil {
			t.Fatal(err)
		}
		m.Connect(7, cfg)
		time.Sleep(time.Minute)
		synctest.Wait()
		if err := m.Previous(7, instance.Adder{By: "dj"}); !errors.Is(err, instance.ErrNothingBefore) {
			t.Errorf("previous after a disconnect = %v, want ErrNothingBefore", err)
		}
	})
}

func TestPreviousEndsAPauseWhenItStartsTheTrackAgainAndWhenItGoesBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "a"), 0), false)
		mustEnqueue(t, m, 7, item(tr(2, "b"), 0), false)
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(4 * time.Second)
		sess := p.Live()[0]
		// plays reports whether audio reaches the Voice server over the
		// next second.
		plays := func() bool {
			synctest.Wait()
			before := len(sess.Audio())
			time.Sleep(time.Second)
			synctest.Wait()
			return len(sess.Audio()) > before
		}

		// Later in a Track, previous starts it again, playing.
		if err := m.Pause(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Paused || playing(m, 7) != 2 || !near(position(st), 0) {
			t.Errorf("after previous while paused 4 s in: status = %+v, want 2 playing from the start", st)
		}
		if !plays() {
			t.Error("no audio after previous started the paused Track again")
		}

		// Early in it, previous goes back to the Track before, playing.
		if err := m.Pause(7); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := m.Status(7); st.Paused || playing(m, 7) != 1 || !equal(queued(m, 7), []int64{2}) {
			t.Errorf("after previous while paused 1 s in: status = %+v, want 1 playing and 2 queued", st)
		}
		if !plays() {
			t.Error("no audio after previous went back from a paused Track")
		}
	})
}

func TestTheDescriptionShowsTheTrackPlayingAfterPreviousEndsAPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLibrary(t, store.InstanceSettings{NowPlayingInDescription: true})
		m, p := newManagerWithLibrary(t, l)
		m.Connect(l.in.ID, cfg)
		synctest.Wait()
		s := p.Live()[0]

		// With no history, previous starts the paused Track again.
		if err := m.Play(l.in.ID, l.tracks[0]); err != nil {
			t.Fatal(err)
		}
		if err := m.Pause(l.in.ID); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if d := s.Description(); d != "⏸ New Order – Blue Monday" {
			t.Fatalf("description while paused = %q, want the Track marked paused", d)
		}
		if err := m.Previous(l.in.ID, instance.Adder{By: "dj"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if d := s.Description(); d != "♪ New Order – Blue Monday" {
			t.Errorf("description after previous started the paused Track again = %q, want it playing", d)
		}

		// With history, previous goes back from the paused Track.
		if err := m.Play(l.in.ID, l.tracks[1]); err != nil {
			t.Fatal(err)
		}
		if err := m.Pause(l.in.ID); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if d := s.Description(); d != "⏸ Untitled" {
			t.Fatalf("description while paused = %q, want the Track marked paused", d)
		}
		if err := m.Previous(l.in.ID, instance.Adder{By: "dj"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if d := s.Description(); d != "♪ New Order – Blue Monday" {
			t.Errorf("description after previous went back from the paused Track = %q, want the Track before playing", d)
		}
	})
}

func TestATrackPreviousReplaysKeepsItsOriginalAdderWhenItReturnsToTheQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "a"), 10), false)
		mustEnqueue(t, m, 7, item(tr(2, "b"), 20), false)
		mustEnqueue(t, m, 7, item(tr(3, "c"), 30), false)
		for range 2 {
			if err := m.Next(7); err != nil {
				t.Fatal(err)
			}
		}

		// Back to 2, then back past it to 1: 2, which previous replayed,
		// returns to the Queue still added by 20.
		for range 2 {
			if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
				t.Fatal(err)
			}
		}
		q := m.Status(7).Queue
		if got := playing(m, 7); got != 1 || !equal(queued(m, 7), []int64{2, 3}) {
			t.Fatalf("playing %d, queue %v; want 1, [2 3]", got, queued(m, 7))
		}
		if q[0].AddedBy != 20 || q[1].AddedBy != 30 {
			t.Errorf("queue = %+v, want 2 added by 20 and 3 by 30", q)
		}
	})
}

func TestPreviousAfterStopPlaysTheLatestTrackOfThePlayHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := newPlayingManager(t, func() *audiotest.Source { return audiotest.Tone(5000, 100) })
		m.Connect(7, cfg)
		synctest.Wait()
		mustEnqueue(t, m, 7, item(tr(1, "a"), 10), false)
		mustEnqueue(t, m, 7, item(tr(2, "b"), 20), false)
		if err := m.Next(7); err != nil {
			t.Fatal(err)
		}
		if err := m.Stop(7); err != nil {
			t.Fatal(err)
		}

		// Nothing plays, so the latest Track of the history is the one
		// stop ended, and nothing returns to the Queue.
		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
			t.Fatal(err)
		}
		if got, q := playing(m, 7), queued(m, 7); got != 2 || len(q) != 0 {
			t.Errorf("previous after stop: playing %d, queue %v; want 2, the Track stop ended, and the Queue empty", got, q)
		}
		if err := m.Previous(7, instance.Adder{AddedBy: 99, By: "dj"}); err != nil {
			t.Fatal(err)
		}
		if q := m.Status(7).Queue; playing(m, 7) != 1 || !equal(queued(m, 7), []int64{2}) || q[0].AddedBy != 20 {
			t.Errorf("then previous: playing %d, queue %+v; want 1, and 2 queued, still added by 20", playing(m, 7), q)
		}
	})
}
