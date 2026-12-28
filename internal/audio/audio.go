// Package audio is an Instance's audio pipeline (PRD 3.6): sources decoded
// to PCM, mixed in Go, fed to one long-running Opus encoder, and the
// encoder's frames paced on an absolute 20 ms schedule into a Sink, such as
// a voice.Session.
package audio

import "time"

// The PCM format of the pipeline: signed 16-bit little-endian, interleaved
// stereo at 48 kHz, in frames of 20 ms.
const (
	SampleRate    = 48000
	Channels      = 2
	FrameDuration = 20 * time.Millisecond
	// FrameSamples is the samples per channel in one frame.
	FrameSamples = SampleRate / int(time.Second/FrameDuration)
	// FrameBytes is the size of one frame of PCM.
	FrameBytes = FrameSamples * Channels * 2
)

// MaxBitrate is the highest Opus bitrate music is encoded at, in bit/s:
// stereo music gains nothing audible from more.
const MaxBitrate = 128_000

// Encoder turns frames of PCM into Opus frames: one Opus frame out for each
// FrameBytes of PCM in, in order, though possibly a few frames later. It
// runs for as long as the Instance plays, so that its state carries over
// from one source to the next without a gap.
type Encoder interface {
	// Write hands the encoder one frame of PCM. It may block while the
	// encoder is busy.
	Write(pcm []byte) error
	// ReadFrame returns the next Opus frame, waiting for one if need be.
	ReadFrame() ([]byte, error)
	// SetBitrate sets the bitrate, in bit/s, of the frames written from now
	// on.
	SetBitrate(bitrate int)
	// Close stops the encoder; a ReadFrame or Write waiting on it returns.
	Close() error
}

// Sink is where the Player sends its Opus frames: a Voice server.
type Sink interface {
	// SendOpus sends one 20 ms Opus frame; an empty frame marks the end
	// of the audio for now. An error means the frame didn't go out.
	SendOpus(frame []byte) error
}
