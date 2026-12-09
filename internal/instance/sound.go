package instance

import (
	"fmt"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

// Sound is a Sound as an Instance plays it: over the music, never in the
// Queue, the play history or the play counts.
type Sound struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Path is the file the Sound's audio is in.
	Path string `json:"-"`
	// Volume is its own volume in percent, 1 to 100; 0 plays it at 100.
	Volume int `json:"-"`
}

// NewSound is the Library's Sound s, whose audio is in the file at path,
// as an Instance plays it.
func NewSound(s store.Sound, path string) Sound {
	return Sound{ID: s.ID, Name: s.Name, Path: path, Volume: s.Volume}
}

// PlaySound plays s on the connected Instance over its music, in place of
// any Sound that plays there now. The music ducks to the Instance's Sound
// duck volume until the Sound ends; its position, pause and end are
// untouched. It is refused while the Instance isn't connected.
func (m *Manager) PlaySound(id int64, s Sound) error {
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped || r.session == nil {
		return ErrNotConnected
	}
	if err := r.startPlayerLocked(); err != nil {
		return err
	}
	src, err := m.o.Decode(s.Path, 0)
	if err != nil {
		return fmt.Errorf("decode the Sound: %w", err)
	}
	r.player.PlaySound(src, r.soundGainLocked(s), s)
	r.applyGainLocked()
	m.Changed(id)
	return nil
}

// StopSound ends the Sound that plays on the Instance, if any; the music
// plays on at its volume. Stopping when no Sound plays changes nothing.
func (m *Manager) StopSound(id int64) error {
	r := m.running(id)
	if r == nil {
		return ErrNotConnected
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.player != nil && r.player.Sound() != nil {
		r.player.StopSound()
		r.applyGainLocked()
		m.Changed(id)
	}
	return nil
}

// soundEnded brings the music back to its volume after a Sound ended on
// its own.
func (r *run) soundEnded(any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.applyGainLocked()
	r.m.Changed(r.id)
}

// soundGainLocked is the Player's gain for s: the Instance's volume times
// the Sound's own. Neither talk nor Alone mode touch it. r.mu is held.
func (r *run) soundGainLocked(s Sound) float64 {
	own := s.Volume
	if own <= 0 {
		own = 100
	}
	return gain(r.m.volume(r.id) * own / 100)
}
