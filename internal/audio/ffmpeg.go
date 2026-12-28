package audio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// pcmArgs describe the pipeline's PCM format to FFmpeg.
var pcmArgs = []string{"-f", "s16le", "-ar", strconv.Itoa(SampleRate), "-ac", strconv.Itoa(Channels)}

// FFmpegOptions configures the FFmpeg encoder.
type FFmpegOptions struct {
	// Bitrate is the constant Opus bitrate in bit/s to start with; zero means
	// MaxBitrate.
	Bitrate int
	Log     *slog.Logger
}

// ffmpegEncoder encodes with one FFmpeg process at a time. FFmpeg can't change
// its bitrate, so a new bitrate takes a new process: the next frame goes to
// that one, while the frames the old one still holds are read first. Opus
// decoders take the seam for a small loss at most.
type ffmpegEncoder struct {
	log *slog.Logger

	mu sync.Mutex
	// procs are the processes with frames still to read, the one that is
	// written to last. There is always one.
	procs []*opusProcess
	// bitrate is what the next frame is to be encoded at.
	bitrate int
	closed  bool
}

// NewFFmpegEncoder starts an FFmpeg process that encodes to constant-bitrate
// Opus in 20 ms frames: at 128 kbit/s, a frame is about 320 bytes.
func NewFFmpegEncoder(o FFmpegOptions) (Encoder, error) {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	bitrate := o.Bitrate
	if bitrate == 0 {
		bitrate = MaxBitrate
	}
	p, err := startOpusProcess(bitrate, log)
	if err != nil {
		return nil, err
	}
	return &ffmpegEncoder{log: log, bitrate: bitrate, procs: []*opusProcess{p}}, nil
}

func (e *ffmpegEncoder) SetBitrate(bitrate int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.bitrate = bitrate
}

var errEncoderClosed = errors.New("the encoder is closed")

func (e *ffmpegEncoder) Write(pcm []byte) error {
	p, old, err := e.next()
	if err != nil {
		return err
	}
	if old != nil {
		// It then gives out the frames it holds on to.
		_ = old.stdin.Close()
	}
	_, err = p.stdin.Write(pcm)
	return err
}

// next returns the process that encodes the next frame, and the one it takes
// over from, if any.
func (e *ffmpegEncoder) next() (p, old *opusProcess, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, nil, errEncoderClosed
	}
	p = e.procs[len(e.procs)-1]
	if e.bitrate != p.bitrate {
		started, err := startOpusProcess(e.bitrate, e.log)
		if err != nil {
			// Music at another bitrate is better than none.
			e.log.Error("couldn't change the bitrate of the audio", "err", err)
			e.bitrate = p.bitrate
		} else {
			old, p = p, started
			old.finished = true
			e.procs = append(e.procs, p)
		}
	}
	p.written++
	return p, old, nil
}

func (e *ffmpegEncoder) ReadFrame() ([]byte, error) {
	for {
		p := e.reading()
		f, err := p.readFrame()
		e.mu.Lock()
		if p.done() {
			// This is what FFmpeg pads the end with, not one of the frames.
			e.mu.Unlock()
			continue
		}
		p.read++
		e.mu.Unlock()
		return f, err
	}
}

// reading returns the process the next frame comes from, and ends those that
// have given out all of theirs.
func (e *ffmpegEncoder) reading() *opusProcess {
	e.mu.Lock()
	defer e.mu.Unlock()
	for e.procs[0].done() {
		e.procs[0].stop()
		e.procs = e.procs[1:]
	}
	return e.procs[0]
}

func (e *ffmpegEncoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	for _, p := range e.procs {
		p.stop()
	}
	return nil
}

// opusProcess is an FFmpeg process that encodes PCM from its stdin into
// Ogg/Opus on its stdout, which it demuxes.
type opusProcess struct {
	bitrate int
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	stdin   io.WriteCloser
	ogg     *oggReader
	once    sync.Once

	// written and read count the frames, and finished is set once another
	// process has taken over; ffmpegEncoder.mu guards them.
	written, read int
	finished      bool
}

func startOpusProcess(bitrate int, log *slog.Logger) (*opusProcess, error) {
	// The input is raw PCM of a known format: nothing to probe. FFmpeg would
	// otherwise read up to 5 MB (26 s) of it before encoding any, far more than
	// the Player ever has in flight.
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-probesize", "32"}
	args = append(args, pcmArgs...)
	args = append(args, "-i", "pipe:0",
		"-c:a", "libopus", "-b:a", strconv.Itoa(bitrate), "-vbr", "off",
		"-frame_duration", strconv.Itoa(int(FrameDuration/time.Millisecond)), "-application", "audio",
		// One Ogg page per packet, written at once: the pacer waits on
		// every frame.
		"-page_duration", strconv.Itoa(int(FrameDuration/time.Microsecond)), "-flush_packets", "1",
		"-f", "ogg", "pipe:1")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stderr = &logWriter{log: log, msg: "ffmpeg encoder"}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("start FFmpeg: %w", err)
	}
	return &opusProcess{bitrate: bitrate, cmd: cmd, cancel: cancel, stdin: stdin, ogg: newOggReader(stdout)}, nil
}

// done reports whether every frame has been read from a process that gets no
// more.
func (p *opusProcess) done() bool { return p.finished && p.read >= p.written }

func (p *opusProcess) readFrame() ([]byte, error) {
	for {
		f, err := p.ogg.next()
		if err != nil {
			return nil, err
		}
		if !isOpusHeader(f) {
			return f, nil
		}
	}
}

func (p *opusProcess) stop() {
	p.once.Do(func() {
		_ = p.stdin.Close()
		p.cancel()
		_ = p.cmd.Wait()
	})
}

// Decode starts decoding the audio file at path to the pipeline's PCM,
// from the position from on (FFmpeg's input seeking). The decoder runs
// until its output is read to the end or it is closed.
func Decode(path string, from time.Duration) (io.ReadCloser, error) {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if from > 0 {
		args = append(args, "-ss", strconv.FormatFloat(from.Seconds(), 'f', 3, 64))
	}
	args = append(args, "-i", "file:"+path, "-vn")
	args = append(args, pcmArgs...)
	args = append(args, "pipe:1")
	return startDecoder(args, nil)
}

// DecodeReader starts decoding the audio read from r, such as a live
// Stream as yt-dlp fetches it, to the pipeline's PCM. Nothing is written
// to disk. The decoder runs until r ends or it is closed; closing it
// doesn't close r.
func DecodeReader(r io.Reader) (io.ReadCloser, error) {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-i", "pipe:0", "-vn"}
	args = append(args, pcmArgs...)
	args = append(args, "pipe:1")
	return startDecoder(args, r)
}

// startDecoder runs FFmpeg with args, which write PCM to its standard
// output, reading stdin, if not nil, on its standard input.
func startDecoder(args []string, stdin io.Reader) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stdin = stdin
	// Waiting for FFmpeg includes copying stdin, which may block on a
	// source that stalls.
	cmd.WaitDelay = 5 * time.Second
	stderr := &tailBuffer{}
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("start FFmpeg: %w", err)
	}
	return &decoder{cmd: cmd, cancel: cancel, out: out, stderr: stderr}, nil
}

// Stream starts decoding the live audio at the http or https link url to
// the pipeline's PCM, reconnecting when the connection drops. FFmpeg may
// open only network protocols, so a playlist the link serves can't point
// it at a local file. Nothing is written to disk. The decoder runs until
// the stream ends or it is closed.
func Stream(url string) (io.ReadCloser, error) {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin",
		"-protocol_whitelist", "http,https,tcp,tls,crypto",
		"-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "10",
		"-i", url, "-vn"}
	args = append(args, pcmArgs...)
	args = append(args, "pipe:1")
	return startDecoder(args, nil)
}

type decoder struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	out    io.Reader
	stderr *tailBuffer
	once   sync.Once
	err    error
}

// Read reads PCM. At the end it reports how FFmpeg exited: io.EOF if it
// decoded the whole file.
func (d *decoder) Read(p []byte) (int, error) {
	n, err := d.out.Read(p)
	if errors.Is(err, io.EOF) {
		if werr := d.wait(); werr != nil {
			return n, fmt.Errorf("decode: %w: %s", werr, d.stderr)
		}
	}
	return n, err
}

func (d *decoder) Close() error {
	d.cancel()
	_ = d.wait()
	return nil
}

func (d *decoder) wait() error {
	d.once.Do(func() { d.err = d.cmd.Wait() })
	return d.err
}

// ErrNotAudio is a file FFmpeg can't read audio from.
var ErrNotAudio = errors.New("not an audio file")

// Info is what Probe learns about an audio file.
type Info struct {
	Title    string
	Artist   string
	Album    string
	Duration time.Duration
	// HasCover reports whether the file has cover art, which Cover reads.
	HasCover bool
}

// Probe reads an audio file's tags and length with ffprobe. A file without
// an audio stream is ErrNotAudio.
func Probe(ctx context.Context, path string) (Info, error) {
	cmd := exec.CommandContext(ctx, "ffprobe", "-hide_banner", "-loglevel", "error",
		"-show_entries", "format=duration:format_tags:stream=codec_type:stream_tags:stream_disposition=attached_pic",
		"-of", "json", "file:"+path)
	stderr := &tailBuffer{}
	cmd.Stderr = stderr
	out, err := cmd.Output()
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && ctx.Err() == nil {
		return Info{}, fmt.Errorf("%w: %s (%w)", ErrNotAudio, stderr, exitErr)
	}
	if err != nil {
		return Info{}, fmt.Errorf("run ffprobe: %w", err)
	}
	var probe struct {
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
		Streams []struct {
			CodecType   string            `json:"codec_type"`
			Tags        map[string]string `json:"tags"`
			Disposition struct {
				AttachedPic int `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &probe); err != nil {
		return Info{}, fmt.Errorf("read ffprobe's output: %w", err)
	}
	// Tags are in the container (ID3, FLAC) or on the stream (Ogg), in
	// any case.
	tags := map[string]string{}
	add := func(m map[string]string) {
		for k, v := range m {
			k = strings.ToLower(k)
			if _, ok := tags[k]; !ok && strings.TrimSpace(v) != "" {
				tags[k] = strings.TrimSpace(v)
			}
		}
	}
	add(probe.Format.Tags)
	hasAudio, hasCover := false, false
	for _, s := range probe.Streams {
		switch {
		case s.CodecType == "audio":
			hasAudio = true
			add(s.Tags)
		case s.CodecType == "video" && s.Disposition.AttachedPic == 1:
			hasCover = true
		}
	}
	if !hasAudio {
		return Info{}, ErrNotAudio
	}
	info := Info{Title: tags["title"], Artist: tags["artist"], Album: tags["album"], HasCover: hasCover}
	if secs, err := strconv.ParseFloat(probe.Format.Duration, 64); err == nil && secs > 0 {
		info.Duration = time.Duration(secs * float64(time.Second))
	}
	return info, nil
}

// ErrNoCover is an audio file without cover art.
var ErrNoCover = errors.New("no cover art")

// maxCoverBytes bounds the cover art Cover reads.
const maxCoverBytes = 16 << 20

// Cover returns the cover art embedded in the audio file at path, as the
// image file it was stored as (usually JPEG or PNG).
func Cover(ctx context.Context, path string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-nostdin",
		"-i", "file:"+path,
		// Video streams minus those that aren't attached pictures: the
		// cover art, never a music video.
		"-map", "0:v", "-map", "-0:V", "-an", "-c:v", "copy", "-frames:v", "1",
		"-f", "image2pipe", "pipe:1")
	stderr := &tailBuffer{}
	cmd.Stderr = stderr
	img := &cappedBuffer{max: maxCoverBytes}
	cmd.Stdout = img
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if img.over {
		return nil, fmt.Errorf("cover art is over %d MiB", maxCoverBytes>>20)
	}
	// Without a video stream FFmpeg fails on the -map; with one but no
	// picture, it writes nothing.
	if err != nil || img.Len() == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNoCover, stderr)
	}
	return img.Bytes(), nil
}

// cappedBuffer is a buffer that refuses to grow past max bytes.
type cappedBuffer struct {
	bytes.Buffer
	max  int
	over bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.max {
		b.over = true
		return 0, errors.New("too much data")
	}
	return b.Buffer.Write(p)
}

// tailBuffer keeps the last bytes written to it, for error messages.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

const tailBytes = 512

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > tailBytes {
		t.buf = t.buf[len(t.buf)-tailBytes:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(bytes.TrimSpace(t.buf))
}

// logWriter logs each line written to it.
type logWriter struct {
	log *slog.Logger
	msg string
}

func (w *logWriter) Write(p []byte) (int, error) {
	for line := range strings.SplitSeq(strings.TrimSpace(string(p)), "\n") {
		if line != "" {
			w.log.Warn(w.msg, "output", line)
		}
	}
	return len(p), nil
}
