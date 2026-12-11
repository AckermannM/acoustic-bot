package instance

import (
	"io"
	"sync"
	"sync/atomic"

	"github.com/AckermannM/acoustic-bot/internal/progress"
)

// Buffering is why the item that plays has no audio yet. The item is
// Status.Playing; its position holds still until the audio starts.
type Buffering struct {
	Reason BufferReason `json:"reason"`
	// Egress names the Egress waited for (BufferWaitingForEgress).
	Egress string `json:"egress,omitempty"`
}

// BufferReason is why an item is buffering.
type BufferReason string

const (
	// BufferFetching is a Stream whose audio is being fetched.
	BufferFetching BufferReason = "fetching"
	// BufferDownloading is a pending item being downloaded into the
	// Library.
	BufferDownloading BufferReason = "downloading"
	// BufferWaitingForEgress is an item waiting for one of its
	// requester's Egresses to come online; Buffering.Egress names it.
	BufferWaitingForEgress BufferReason = "waiting-for-egress"
)

// text is what the description says while t buffers for b's reason.
func (b Buffering) text(t Track) string {
	switch b.Reason {
	case BufferWaitingForEgress:
		return "Waiting for Egress " + b.Egress + " …"
	case BufferDownloading:
		return "Downloading " + t.Title + " …"
	default:
		return "Fetching " + t.Title + " …"
	}
}

// buffer follows one start of an item whose audio may not be there yet:
// it buffers from the first Report that says why it waits (package
// progress) until its source gives audio. An item whose audio is there at
// once never buffers.
type buffer struct {
	r *run
	// fetching is the reason a Fetching Report stands for: BufferFetching
	// for a Stream; a pending item's download is BufferDownloading.
	fetching BufferReason

	audible atomic.Bool
	mu      sync.Mutex
	state   *Buffering
}

// newBuffer returns a buffer for a start on r whose fetch stands for the
// reason fetching.
func (r *run) newBuffer(fetching BufferReason) *buffer {
	return &buffer{r: r, fetching: fetching}
}

// tell is the progress listener for the start's audio: it buffers for the
// reason r gives. It doesn't block.
func (b *buffer) tell(r progress.Report) {
	var st Buffering
	switch r.Phase {
	case progress.WaitingForEgress:
		st = Buffering{Reason: BufferWaitingForEgress, Egress: r.Egress}
	case progress.Fetching:
		st = Buffering{Reason: b.fetching}
	default:
		return
	}
	b.mu.Lock()
	if b.audible.Load() || (b.state != nil && *b.state == st) {
		b.mu.Unlock()
		return
	}
	b.state = &st
	b.mu.Unlock()
	go b.r.buffered(b)
}

// heard ends buffering: the audio started.
func (b *buffer) heard() {
	if b.audible.Load() {
		return
	}
	b.mu.Lock()
	b.audible.Store(true)
	was := b.state != nil
	b.state = nil
	b.mu.Unlock()
	if was {
		go b.r.buffered(b)
	}
}

// status is why the start buffers, or nil while it doesn't.
func (b *buffer) status() *Buffering {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == nil {
		return nil
	}
	st := *b.state
	return &st
}

// source is src, ending b's buffering with its first audio.
func (b *buffer) source(src io.ReadCloser) io.ReadCloser {
	return buffering{ReadCloser: src, b: b}
}

type buffering struct {
	io.ReadCloser
	b *buffer
}

func (s buffering) Read(p []byte) (int, error) {
	n, err := s.ReadCloser.Read(p)
	if n > 0 {
		s.b.heard()
	}
	return n, err
}

// buffered tells watchers that b started or stopped buffering and
// describes the Instance anew, as long as b's start is what plays.
func (r *run) buffered(b *buffer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.player == nil {
		return
	}
	if p, ok := r.player.Playing().(playing); ok && p.buffer == b {
		r.describeLocked()
	}
}
