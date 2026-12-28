// Package audiotest has in-memory stand-ins for the audio pipeline's
// encoder, sources and sink, for tests that run under testing/synctest.
package audiotest

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
)

// Encoder is a fake audio.Encoder. Each "Opus frame" it makes is the first
// stereo sample of its PCM frame, so a test can read the level and order of
// what was sent.
type Encoder struct {
	frames chan []byte
	once   sync.Once
	done   chan struct{}

	mu      sync.Mutex
	bitrate int
}

var _ audio.Encoder = (*Encoder)(nil)

// NewEncoder returns an Encoder.
func NewEncoder() *Encoder {
	return &Encoder{frames: make(chan []byte, 4096), done: make(chan struct{})}
}

func (e *Encoder) Write(pcm []byte) error {
	select {
	case <-e.done:
		return errors.New("audiotest: encoder closed")
	case e.frames <- append([]byte(nil), pcm[:4]...):
		return nil
	}
}

func (e *Encoder) ReadFrame() ([]byte, error) {
	select {
	case f := <-e.frames:
		return f, nil
	case <-e.done:
		return nil, io.EOF
	}
}

// SetBitrate records the bitrate, which changes nothing about the frames.
func (e *Encoder) SetBitrate(bitrate int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.bitrate = bitrate
}

// Bitrate returns the bitrate set last, 0 if none was.
func (e *Encoder) Bitrate() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.bitrate
}

func (e *Encoder) Close() error {
	e.once.Do(func() { close(e.done) })
	return nil
}

// Closed reports whether Close was called.
func (e *Encoder) Closed() bool {
	select {
	case <-e.done:
		return true
	default:
		return false
	}
}

// NewEncoderFunc returns a function that makes fake Encoders, for code that
// starts its own.
func NewEncoderFunc() func(bitrate int) (audio.Encoder, error) {
	return func(bitrate int) (audio.Encoder, error) {
		e := NewEncoder()
		e.SetBitrate(bitrate)
		return e, nil
	}
}

// Source is PCM audio in memory.
type Source struct {
	r      io.Reader
	mu     sync.Mutex
	closed bool
}

// Tone returns frames frames of PCM at one constant level.
func Tone(frames int, level int16) *Source {
	return source(frames, func(int) int16 { return level })
}

// Ramp returns frames frames of PCM, frame i at level i.
func Ramp(frames int) *Source {
	return RampFrom(0, frames)
}

// RampFrom is the part of Ramp(frames) from frame first on: frame i of it
// is at level first+i. Past the end it is empty.
func RampFrom(first, frames int) *Source {
	return source(max(frames-first, 0), func(i int) int16 { return int16(first + i) })
}

func source(frames int, level func(i int) int16) *Source {
	buf := make([]byte, frames*audio.FrameBytes)
	for i := range frames {
		f := buf[i*audio.FrameBytes : (i+1)*audio.FrameBytes]
		for j := 0; j < len(f); j += 2 {
			binary.LittleEndian.PutUint16(f[j:], uint16(level(i)))
		}
	}
	return &Source{r: bytes.NewReader(buf)}
}

func (s *Source) Read(p []byte) (int, error) { return s.r.Read(p) }

func (s *Source) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

// Closed reports whether Close was called.
func (s *Source) Closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// Frame is one frame a Sink received.
type Frame struct {
	Data []byte
	At   time.Time
}

// Sink is a fake audio.Sink.
type Sink struct {
	mu     sync.Mutex
	frames []Frame
	ended  bool
	fail   bool
}

var _ audio.Sink = (*Sink)(nil)

// SendOpus records frame; an empty one marks the end of the audio.
func (s *Sink) SendOpus(frame []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("audiotest: not connected")
	}
	if len(frame) == 0 {
		s.ended = true
		return nil
	}
	s.ended = false
	s.frames = append(s.frames, Frame{Data: append([]byte(nil), frame...), At: time.Now()})
	return nil
}

// Fail makes sends fail, as on a connection that dropped, or work again.
func (s *Sink) Fail(fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = fail
}

// Audio returns the audio frames received so far.
func (s *Sink) Audio() []Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Frame(nil), s.frames...)
}

// Ended reports whether an end marker came after the last audio frame.
func (s *Sink) Ended() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended
}
