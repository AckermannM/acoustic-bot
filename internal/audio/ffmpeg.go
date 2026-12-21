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
	// Bitrate is the constant Opus bitrate in bit/s; zero means 128 kbit/s,
	// 320-byte frames.
	Bitrate int
	Log     *slog.Logger
}

// ffmpegEncoder is an FFmpeg process that encodes PCM from its stdin into
// Ogg/Opus on its stdout, which it demuxes.
type ffmpegEncoder struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	stdin  io.WriteCloser
	ogg    *oggReader
	once   sync.Once
	err    error
}

// NewFFmpegEncoder starts an FFmpeg process that encodes to constant-bitrate
// Opus in 20 ms frames, which no frame can exceed MaxFrameSize at.
func NewFFmpegEncoder(o FFmpegOptions) (Encoder, error) {
	bitrate := o.Bitrate
	if bitrate == 0 {
		bitrate = 128_000
	}
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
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
	return &ffmpegEncoder{cmd: cmd, cancel: cancel, stdin: stdin, ogg: newOggReader(stdout)}, nil
}

func (e *ffmpegEncoder) Write(pcm []byte) error {
	_, err := e.stdin.Write(pcm)
	return err
}

func (e *ffmpegEncoder) ReadFrame() ([]byte, error) {
	for {
		p, err := e.ogg.next()
		if err != nil {
			return nil, err
		}
		if !isOpusHeader(p) {
			return p, nil
		}
	}
}

func (e *ffmpegEncoder) Close() error {
	e.once.Do(func() {
		e.stdin.Close()
		e.cancel()
		e.err = e.cmd.Wait()
	})
	return nil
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
