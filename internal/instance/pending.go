package instance

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// Saved makes every pending item of the save job, from link, the Library
// Track t it was saved as, wherever an Instance has it queued, playing or
// in its play history.
func (m *Manager) Saved(job int64, link string, t Track) {
	m.rename(func(p *Track) bool {
		if p.Pending != job || p.URL != link {
			return false
		}
		*p = t
		return true
	})
}

// Unpend removes the pending items of the save job from link, which
// couldn't be saved, from every Instance's Queue and play history.
func (m *Manager) Unpend(job int64, link string) {
	m.forgetAll(func(t Track) bool { return t.Pending == job && t.URL == link })
}

// ForgetPending removes the pending items of the save job, which stopped,
// from every Instance's Queue and play history: all but those from keep,
// which it still downloads, "" for none.
func (m *Manager) ForgetPending(job int64, keep string) {
	m.forgetAll(func(t Track) bool { return t.Pending == job && (keep == "" || t.URL != keep) })
}

// errPendingClosed is a pending item's audio read after it was closed.
var errPendingClosed = errors.New("the pending item's audio was closed")

// pendingSource returns the audio of the pending item t from the position
// from on: its first read waits, on ctx, until t is saved, then decodes
// the Library Track it became.
func (r *run) pendingSource(ctx context.Context, t Track, from time.Duration) io.ReadCloser {
	ctx, cancel := context.WithCancel(ctx)
	await, decode := r.m.o.AwaitPending, r.m.o.Decode
	return &awaited{cancel: cancel, open: func() (io.ReadCloser, error) {
		saved, err := await(ctx, t)
		if err != nil {
			return nil, err
		}
		return decode(saved.Path, from)
	}}
}

// awaited is audio that opens on its first read.
type awaited struct {
	once   sync.Once
	open   func() (io.ReadCloser, error)
	cancel context.CancelFunc

	mu     sync.Mutex
	src    io.ReadCloser
	err    error
	closed bool
}

func (a *awaited) Read(b []byte) (int, error) {
	a.once.Do(func() {
		src, err := a.open()
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.closed && src != nil {
			src.Close()
			src, err = nil, errPendingClosed
		}
		a.src, a.err = src, err
	})
	a.mu.Lock()
	src, err := a.src, a.err
	if a.closed {
		err = errPendingClosed
	}
	a.mu.Unlock()
	if err != nil {
		return 0, err
	}
	return src.Read(b)
}

// Close stops the audio, or the wait for it.
func (a *awaited) Close() error {
	a.cancel()
	a.mu.Lock()
	src := a.src
	a.src, a.closed = nil, true
	a.mu.Unlock()
	if src != nil {
		return src.Close()
	}
	return nil
}
