package store

import "sync"

// LibraryWatcher hears which folders' contents changed: Tracks added,
// edited, moved or deleted in them, and folders created, renamed, moved or
// deleted in them. Changes come together until they are collected, so a
// slow LibraryWatcher never holds anything up.
type LibraryWatcher struct {
	s *Store
	c chan struct{}

	mu      sync.Mutex
	pending map[int64]bool
}

// libraryWatchers are the Store's LibraryWatchers.
type libraryWatchers struct {
	mu  sync.Mutex
	all map[*LibraryWatcher]bool
}

// WatchLibrary returns a new LibraryWatcher. Close it when done.
func (s *Store) WatchLibrary() *LibraryWatcher {
	w := &LibraryWatcher{s: s, c: make(chan struct{}, 1), pending: map[int64]bool{}}
	s.watchers.mu.Lock()
	defer s.watchers.mu.Unlock()
	if s.watchers.all == nil {
		s.watchers.all = map[*LibraryWatcher]bool{}
	}
	s.watchers.all[w] = true
	return w
}

// C has a value when something changed since the last Changed.
func (w *LibraryWatcher) C() <-chan struct{} { return w.c }

// Changed returns the folders whose contents changed since it was last
// called, each once, in no particular order; 0 is the top of the Library.
func (w *LibraryWatcher) Changed() []int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]int64, 0, len(w.pending))
	for id := range w.pending {
		out = append(out, id)
	}
	clear(w.pending)
	return out
}

// Close stops the LibraryWatcher.
func (w *LibraryWatcher) Close() {
	w.s.watchers.mu.Lock()
	defer w.s.watchers.mu.Unlock()
	delete(w.s.watchers.all, w)
}

// libraryChanged tells every LibraryWatcher that the contents of these
// folders changed, 0 for the top of the Library. Every store method that
// changes the Library calls it once its change is committed, naming each
// folder a Track or folder left or entered, and a renamed, moved or deleted
// folder itself, since it shows its own name.
func (s *Store) libraryChanged(folders ...int64) {
	s.watchers.mu.Lock()
	defer s.watchers.mu.Unlock()
	for w := range s.watchers.all {
		w.mu.Lock()
		for _, f := range folders {
			w.pending[f] = true
		}
		w.mu.Unlock()
		select {
		case w.c <- struct{}{}:
		default:
		}
	}
}
