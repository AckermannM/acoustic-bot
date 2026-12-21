package instance

import (
	"errors"
	"math/rand/v2"
	"slices"
)

// Playlist is a Playlist as an Instance plays it: its Tracks as they were
// when it started. Edits made while it plays apply the next time it
// starts.
type Playlist struct {
	ID     int64
	Name   string
	Tracks []Track
}

// PlaylistStatus is the Playlist an Instance plays, between Queue items
// too.
type PlaylistStatus struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Position is where in the Playlist the Track that played last from it
	// is, counted from 1; 0 before the first.
	Position int `json:"position"`
	// Length is how many Tracks the Playlist has.
	Length int `json:"length"`
}

// Source is what an Instance plays when it starts or runs out of things to
// play: a Track or a Playlist. The zero Source is nothing.
type Source struct {
	Track    *Track
	Playlist *Playlist
}

// ErrEmptyPlaylist is returned for a Playlist without Tracks.
var ErrEmptyPlaylist = errors.New("the Playlist has no Tracks")

// errNothingStarts is returned when none of a Playlist's Tracks start.
var errNothingStarts = errors.New("none of the Playlist's Tracks start")

// errNoSuchIndex is returned for a start outside the Playlist.
var errNoSuchIndex = errors.New("the Playlist has no Track at that index")

// activePlaylist is the Playlist a run plays and where it stands.
type activePlaylist struct {
	p Playlist
	// order holds indices into p.Tracks, in the order they play.
	order []int
	// at is the index into order of the Track that played last; -1
	// before the first.
	at int
}

func newActivePlaylist(p Playlist, shuffle bool) *activePlaylist {
	a := &activePlaylist{p: p, at: -1}
	a.order = a.fresh(shuffle)
	return a
}

// newActivePlaylistAt starts p at its Track at index at. In order, the
// Tracks before it are skipped; shuffled, every other Track follows in a
// random order. Repeat starts over with a whole new round either way.
func newActivePlaylistAt(p Playlist, at int, shuffle bool) *activePlaylist {
	a := &activePlaylist{p: p, at: -1}
	if !shuffle {
		a.order = a.fresh(false)[at:]
		return a
	}
	rest := slices.DeleteFunc(a.fresh(true), func(i int) bool { return i == at })
	a.order = append([]int{at}, rest...)
	return a
}

// fresh returns a play order for the whole Playlist: in order, or
// shuffled.
func (a *activePlaylist) fresh(shuffle bool) []int {
	order := make([]int, len(a.p.Tracks))
	for i := range order {
		order[i] = i
	}
	if shuffle {
		rand.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	}
	return order
}

// reorder applies a change of shuffle to what is left to play. Shuffled,
// the Tracks not played yet come in a random order; in order, the Playlist
// goes on from the Track that played last.
func (a *activePlaylist) reorder(shuffle bool) {
	if a.at < 0 {
		a.order = a.fresh(shuffle)
		return
	}
	if !shuffle {
		cur := a.order[a.at]
		a.order, a.at = a.fresh(false), cur
		return
	}
	done := make([]bool, len(a.p.Tracks))
	for _, i := range a.order[:a.at+1] {
		done[i] = true
	}
	rest := []int{}
	for i, d := range done {
		if !d {
			rest = append(rest, i)
		}
	}
	rand.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	a.order = append(a.order[:a.at+1:a.at+1], rest...)
}

// next moves on to the Playlist's next Track and returns it, or reports
// that the Playlist is over. With repeat, it starts over instead, in a new
// order if shuffled.
func (a *activePlaylist) next(repeat, shuffle bool) (Track, bool) {
	if a.at+1 >= len(a.order) {
		if !repeat || len(a.order) == 0 {
			return Track{}, false
		}
		a.order, a.at = a.fresh(shuffle), -1
	}
	a.at++
	return a.p.Tracks[a.order[a.at]], true
}

func (a *activePlaylist) status() *PlaylistStatus {
	st := &PlaylistStatus{ID: a.p.ID, Name: a.p.Name, Length: len(a.p.Tracks)}
	if a.at >= 0 {
		st.Position = a.order[a.at] + 1
	}
	return st
}
