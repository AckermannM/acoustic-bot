package instance

import "sync"

// Watcher hears which Instances changed: their connection, what they play,
// their Queue, their volume or the Voice identities in their channel. Changes come together until they are
// collected, so a slow Watcher never holds anything up.
type Watcher struct {
	m *Manager
	c chan struct{}

	mu      sync.Mutex
	pending map[int64]bool
}

// Watch returns a new Watcher. Close it when done.
func (m *Manager) Watch() *Watcher {
	w := &Watcher{m: m, c: make(chan struct{}, 1), pending: map[int64]bool{}}
	m.wmu.Lock()
	defer m.wmu.Unlock()
	m.watchers[w] = true
	return w
}

// C has a value when something changed since the last Changed.
func (w *Watcher) C() <-chan struct{} { return w.c }

// Changed returns the IDs of the Instances that changed since it was last
// called, each once, in no particular order.
func (w *Watcher) Changed() []int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]int64, 0, len(w.pending))
	for id := range w.pending {
		out = append(out, id)
	}
	clear(w.pending)
	return out
}

// Close stops the Watcher.
func (w *Watcher) Close() {
	w.m.wmu.Lock()
	defer w.m.wmu.Unlock()
	delete(w.m.watchers, w)
}

func (w *Watcher) notify(id int64) {
	w.mu.Lock()
	w.pending[id] = true
	w.mu.Unlock()
	select {
	case w.c <- struct{}{}:
	default:
	}
}

// Changed tells every Watcher that the Instance with that ID changed, for
// changes the Manager doesn't make itself, such as new settings.
func (m *Manager) Changed(id int64) {
	m.wmu.Lock()
	defer m.wmu.Unlock()
	for w := range m.watchers {
		w.notify(id)
	}
}
