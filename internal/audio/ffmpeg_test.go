package audio_test

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
)

// needFFmpeg skips the test where FFmpeg isn't installed.
func needFFmpeg(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s isn't installed", bin)
		}
	}
}

// clip writes a sine tone of the given length with tags to a file.
func clip(t *testing.T, seconds int, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration="+strconv.Itoa(seconds),
		"-ac", "2", "-metadata", "title=A Tone", "-metadata", "artist=Test Artist", "-metadata", "album=Tests",
		path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make test clip: %v\n%s", err, out)
	}
	return path
}

// pacingRun is how long the pacing test plays and how strictly it judges
// the frames' timing.
type pacingRun struct {
	seconds int
	// bound is how late any frame may go out after it was due.
	bound time.Duration
	// late is how many frames may go out more than 5 ms after they were due.
	late int
}

// pacing picks the pacing test's run. With ACOUSTIC_BOT_LONG_TESTS=1 it is
// the PRD's criterion: over a 3-minute Track, no frame more than 5 ms late;
// run it on a quiet machine. The default 6 s run checks the pacer's shape
// (an absolute schedule: no drift, no stall, no dropped frame) and allows
// the odd frame up to half a frame late, as a machine busy with the rest of
// the tests delays a goroutine's wake-up now and then.
func pacing() pacingRun {
	if os.Getenv("ACOUSTIC_BOT_LONG_TESTS") == "1" {
		return pacingRun{seconds: 180, bound: 5 * time.Millisecond, late: 0}
	}
	return pacingRun{seconds: 6, bound: audio.FrameDuration / 2, late: 3}
}

// maxFrameSize is the largest Opus frame TeamSpeak takes, in bytes.
const maxFrameSize = 484

func TestFFmpegPlaysAFileInSmallFramesOnTime(t *testing.T) {
	needFFmpeg(t)
	run := pacing()
	seconds := run.seconds
	path := clip(t, seconds, "tone.flac")

	enc, err := audio.NewFFmpegEncoder(audio.FFmpegOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p := audio.NewPlayer(audio.PlayerOptions{Encoder: enc, Volume: 1, MaxFrameSize: maxFrameSize})
	defer p.Close()
	sink := &audiotest.Sink{}
	p.Attach(sink)

	src, err := audio.Decode(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	p.Play(src, "tone")
	deadline := time.Now().Add(time.Duration(seconds)*time.Second + 5*time.Second)
	for !sink.Ended() || p.Playing() != nil {
		if time.Now().After(deadline) {
			t.Fatalf("still playing after %s: %d frames sent", time.Duration(seconds)*time.Second, len(sink.Audio()))
		}
		time.Sleep(50 * time.Millisecond)
	}

	fs := sink.Audio()
	want := seconds * int(time.Second/audio.FrameDuration)
	if len(fs) < want || len(fs) > want+20 {
		t.Errorf("frames sent = %d, want %d of audio plus a short flush", len(fs), want)
	}
	for i, f := range fs {
		if len(f.Data) > maxFrameSize {
			t.Fatalf("frame %d is %d bytes, more than %d", i, len(f.Data), maxFrameSize)
		}
	}
	st := p.Stats()
	t.Logf("stats: %+v", st)
	if st.Late > run.late || st.Dropped != 0 || st.Stalls != 0 {
		t.Errorf("stats = %+v; want at most %d frames more than 5 ms late, none dropped, no stall", st, run.late)
	}
	// Against the clock: frame n goes out within the bound of the first
	// frame plus n × 20 ms.
	start := fs[0].At
	for i, f := range fs {
		due := start.Add(time.Duration(i) * audio.FrameDuration)
		if late := f.At.Sub(due); late > run.bound || late < -time.Millisecond {
			t.Fatalf("frame %d went out %s off its due time", i, late)
		}
	}
}

// TestTheBitrateChangesWithoutLosingAFrame changes it while the encoder
// runs, as when an Instance moves: every frame of audio still comes out, in
// order, at the bitrate it was written at.
func TestTheBitrateChangesWithoutLosingAFrame(t *testing.T) {
	needFFmpeg(t)
	enc, err := audio.NewFFmpegEncoder(audio.FFmpegOptions{Bitrate: 64_000})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = enc.Close() }()
	// At constant bitrate, the size of a 20 ms frame in bytes is the bitrate
	// divided by 400.
	parts := []struct{ bitrate, frames, bytes int }{
		{64_000, 50, 160}, {128_000, 50, 320}, {32_000, 1, 80}, {96_000, 50, 240}, {96_000, 50, 240},
	}
	go func() {
		for _, p := range parts {
			enc.SetBitrate(p.bitrate)
			for range p.frames {
				if err := enc.Write(make([]byte, audio.FrameBytes)); err != nil {
					t.Error(err)
					return
				}
			}
		}
		// What the encoder still holds on to comes out with more input.
		for range 20 {
			_ = enc.Write(make([]byte, audio.FrameBytes))
		}
	}()
	for i, p := range parts {
		for j := range p.frames {
			f, err := enc.ReadFrame()
			if err != nil {
				t.Fatalf("part %d, frame %d: %v", i, j, err)
			}
			if len(f) != p.bytes {
				t.Fatalf("part %d, frame %d is %d bytes, want %d", i, j, len(f), p.bytes)
			}
		}
	}
}

func TestDecodingStartsAtTheGivenPosition(t *testing.T) {
	needFFmpeg(t)
	path := clip(t, 3, "tone.flac")
	for _, c := range []struct {
		from time.Duration
		want time.Duration
	}{{0, 3 * time.Second}, {2 * time.Second, time.Second}, {5 * time.Second, 0}} {
		src, err := audio.Decode(path, c.from)
		if err != nil {
			t.Fatal(err)
		}
		pcm, err := io.ReadAll(src)
		src.Close()
		if err != nil {
			t.Fatalf("decode from %v: %v", c.from, err)
		}
		got := time.Duration(len(pcm)/audio.FrameBytes) * audio.FrameDuration
		if d := got - c.want; d < -40*time.Millisecond || d > 40*time.Millisecond {
			t.Errorf("decoding from %v gave %v of audio, want %v", c.from, got, c.want)
		}
	}
}

func TestAudioIsDecodedAsItIsRead(t *testing.T) {
	needFFmpeg(t)
	f, err := os.Open(clip(t, 2, "tone.webm"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// Not an *os.File, as yt-dlp's output isn't either.
	src, err := audio.DecodeReader(io.MultiReader(f))
	if err != nil {
		t.Fatal(err)
	}
	pcm, err := io.ReadAll(src)
	src.Close()
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	got := time.Duration(len(pcm)/audio.FrameBytes) * audio.FrameDuration
	if d := got - 2*time.Second; d < -100*time.Millisecond || d > 100*time.Millisecond {
		t.Errorf("decoding gave %v of audio, want 2s", got)
	}
}

func TestAStreamIsDecodedFromItsLink(t *testing.T) {
	needFFmpeg(t)
	path := clip(t, 2, "tone.flac")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/flac")
		http.ServeFile(w, r, path)
	}))
	defer srv.Close()

	src, err := audio.Stream(srv.URL + "/live.flac")
	if err != nil {
		t.Fatal(err)
	}
	pcm, err := io.ReadAll(src)
	src.Close()
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	got := time.Duration(len(pcm)/audio.FrameBytes) * audio.FrameDuration
	if d := got - 2*time.Second; d < -100*time.Millisecond || d > 100*time.Millisecond {
		t.Errorf("streaming gave %v of audio, want 2s", got)
	}
}

func TestAStreamOpensOnlyNetworkLinks(t *testing.T) {
	needFFmpeg(t)
	path := clip(t, 1, "tone.flac")
	src, err := audio.Stream("file:" + path)
	if err != nil {
		t.Fatal(err)
	}
	pcm, err := io.ReadAll(src)
	src.Close()
	if err == nil || len(pcm) > 0 {
		t.Errorf("streaming a local file gave %d bytes and error %v, want it refused", len(pcm), err)
	}
}

func TestProbeReadsAnAudioFilesTagsAndLength(t *testing.T) {
	needFFmpeg(t)
	path := clip(t, 3, "tone.mp3")

	info, err := audio.Probe(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "A Tone" || info.Artist != "Test Artist" || info.Album != "Tests" {
		t.Errorf("tags = %+v, want the clip's", info)
	}
	if d := info.Duration; d < 2900*time.Millisecond || d > 3100*time.Millisecond {
		t.Errorf("duration = %s, want about 3s", d)
	}
}

func TestProbeRefusesAFileWithoutAudio(t *testing.T) {
	needFFmpeg(t)
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("not music at all"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := audio.Probe(t.Context(), path); !errors.Is(err, audio.ErrNotAudio) {
		t.Errorf("Probe = %v, want ErrNotAudio", err)
	}
}

// withCover writes the clip at path again with a small PNG as its cover
// art, and returns the new file.
func withCover(t *testing.T, path string) string {
	t.Helper()
	dir := t.TempDir()
	cover := filepath.Join(dir, "cover.png")
	out := filepath.Join(dir, "covered"+filepath.Ext(path))
	for _, args := range [][]string{
		{"-f", "lavfi", "-i", "color=c=red:s=16x16", "-frames:v", "1", cover},
		{"-i", path, "-i", cover, "-map", "0", "-map", "1", "-c", "copy", "-disposition:v", "attached_pic", out},
	} {
		cmd := exec.CommandContext(t.Context(), "ffmpeg", append([]string{"-hide_banner", "-loglevel", "error"}, args...)...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("make clip with cover: %v\n%s", err, b)
		}
	}
	return out
}

func TestCoverArtIsReadFromTheFile(t *testing.T) {
	needFFmpeg(t)
	plain := clip(t, 1, "tone.flac")
	covered := withCover(t, plain)

	info, err := audio.Probe(t.Context(), covered)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasCover {
		t.Error("Probe of a file with cover art: HasCover = false")
	}
	img, err := audio.Cover(t.Context(), covered)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(img, []byte("\x89PNG")) {
		t.Errorf("cover = % x…, want the PNG", img[:min(len(img), 8)])
	}

	if info, err := audio.Probe(t.Context(), plain); err != nil || info.HasCover {
		t.Errorf("Probe of a file without cover art: HasCover = %v, %v; want false", info.HasCover, err)
	}
	if _, err := audio.Cover(t.Context(), plain); !errors.Is(err, audio.ErrNoCover) {
		t.Errorf("Cover of a file without cover art = %v, want ErrNoCover", err)
	}
}
