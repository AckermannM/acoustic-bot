package store

import "sync"

// ChangeWatcher hears of changes to the Library and the Sounds: which
// Library folders' contents changed (Tracks added, edited,
// moved or deleted in them, and folders created, renamed, moved or
// deleted in them), and whether the Sounds, which are not part of the
// Library, changed. It also hears which Users' Voice identities were
// linked or unlinked. Changes come together until they are collected, so a
// slow ChangeWatcher never holds anything up.
type ChangeWatcher struct {
	s *Store
	c chan struct{}

	mu      sync.Mutex
	pending map[int64]bool
	sounds  bool
	// voiceUsers are the Users whose Voice identities changed.
	voiceUsers map[int64]bool
}

// changeWatchers are the Store's ChangeWatchers.
type changeWatchers struct {
	mu  sync.Mutex
	all map[*ChangeWatcher]bool
}

// WatchChanges returns a new ChangeWatcher. Close it when done.
func (s *Store) WatchChanges() *ChangeWatcher {
	w := &ChangeWatcher{s: s, c: make(chan struct{}, 1), pending: map[int64]bool{}, voiceUsers: map[int64]bool{}}
	s.watchers.mu.Lock()
	defer s.watchers.mu.Unlock()
	if s.watchers.all == nil {
		s.watchers.all = map[*ChangeWatcher]bool{}
	}
	s.watchers.all[w] = true
	return w
}

// C has a value when something changed since the last FoldersChanged,
// SoundsChanged or VoiceIdentitiesChanged.
func (w *ChangeWatcher) C() <-chan struct{} { return w.c }

// FoldersChanged returns the folders whose contents changed since it was last
// called, each once, in no particular order; 0 is the top of the Library.
func (w *ChangeWatcher) FoldersChanged() []int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]int64, 0, len(w.pending))
	for id := range w.pending {
		out = append(out, id)
	}
	clear(w.pending)
	return out
}

// SoundsChanged reports whether a Sound was added, edited or deleted
// since it was last called.
func (w *ChangeWatcher) SoundsChanged() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	changed := w.sounds
	w.sounds = false
	return changed
}

// VoiceIdentitiesChanged returns the Users who gained or lost a linked
// Voice identity since it was last called, each once, in no particular
// order.
func (w *ChangeWatcher) VoiceIdentitiesChanged() []int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]int64, 0, len(w.voiceUsers))
	for id := range w.voiceUsers {
		out = append(out, id)
	}
	clear(w.voiceUsers)
	return out
}

// Close stops the ChangeWatcher.
func (w *ChangeWatcher) Close() {
	w.s.watchers.mu.Lock()
	defer w.s.watchers.mu.Unlock()
	delete(w.s.watchers.all, w)
}

// libraryChanged tells every ChangeWatcher that the contents of these
// folders changed, 0 for the top of the Library. Every store method that
// changes the Library calls it once its change is committed, naming each
// folder a Track or folder left or entered, and a renamed, moved or deleted
// folder itself, since it shows its own name.
func (s *Store) libraryChanged(folders ...int64) {
	s.notify(func(w *ChangeWatcher) {
		for _, f := range folders {
			w.pending[f] = true
		}
	})
}

// soundsChanged tells every ChangeWatcher that the Sounds changed. Every
// store method that adds, edits or deletes a Sound calls it once its
// change is committed.
func (s *Store) soundsChanged() {
	s.notify(func(w *ChangeWatcher) { w.sounds = true })
}

// voiceIdentitiesChanged tells every ChangeWatcher that these Users'
// Voice identities changed. Every store method that links or unlinks one
// calls it once its change is committed.
func (s *Store) voiceIdentitiesChanged(users ...int64) {
	s.notify(func(w *ChangeWatcher) {
		for _, u := range users {
			w.voiceUsers[u] = true
		}
	})
}

// notify notes a change in every ChangeWatcher with note, and wakes it.
func (s *Store) notify(note func(*ChangeWatcher)) {
	s.watchers.mu.Lock()
	defer s.watchers.mu.Unlock()
	for w := range s.watchers.all {
		w.mu.Lock()
		note(w)
		w.mu.Unlock()
		select {
		case w.c <- struct{}{}:
		default:
		}
	}
}
