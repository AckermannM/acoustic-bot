package server

import "sync"

// wakeup wakes every listener when something happened that they check for
// themselves, such as a Companion App's grant being revoked. Wakes come
// together until heard, so a slow listener never holds anything up. Its
// zero value is ready to use.
type wakeup struct {
	mu  sync.Mutex
	all map[chan struct{}]bool
}

// listen returns a channel that has a value after each wake, and a func
// that stops listening.
func (w *wakeup) listen() (<-chan struct{}, func()) {
	c := make(chan struct{}, 1)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.all == nil {
		w.all = map[chan struct{}]bool{}
	}
	w.all[c] = true
	return c, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.all, c)
	}
}

// wake wakes every listener.
func (w *wakeup) wake() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for c := range w.all {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}
