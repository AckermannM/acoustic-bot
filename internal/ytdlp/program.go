package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// What a link holds that can't be played or saved. Their texts are fit to
// show whoever sent the link.
var (
	ErrNotStarted    = errors.New("that live stream hasn't started yet")
	ErrEmptyPlaylist = errors.New("that playlist has nothing in it")
)

// Program runs the yt-dlp program at Path ("yt-dlp" on the PATH if "")
// for jobs: it reads what a link holds, downloads its audio, or streams
// live audio from it. Every run goes through the proxy it is given, an
// Egress's (PRD 3.2), or direct for "".
type Program struct {
	Path string
	// Cookies, if an Owner saved some, go to every run.
	Cookies Cookies
}

func (p Program) path() string {
	if p.Path == "" {
		return "yt-dlp"
	}
	return p.Path
}

// common are the arguments every run starts with: no user configuration,
// the proxy ("" forces direct, whatever the environment says), no cache
// of yt-dlp's own on disk, and a copy of the cookies if any are saved.
// Call done once the run has ended.
func (p Program) common(proxy string) (args []string, done func(), err error) {
	args = []string{"--ignore-config", "--no-warnings", "--no-cache-dir", "--socket-timeout", "30", "--proxy", proxy}
	cookies, done, err := p.Cookies.copy()
	if err != nil {
		return nil, nil, err
	}
	if cookies != "" {
		args = append(args, "--cookies", cookies)
	}
	return args, done, nil
}

// Info is what yt-dlp reports about a link: one video, or a playlist and
// its entries, read flat (without opening each).
type Info struct {
	Type        string  `json:"_type"`
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Uploader    string  `json:"uploader"`
	Channel     string  `json:"channel"`
	ArtistName  string  `json:"artist"`
	Creator     string  `json:"creator"`
	Seconds     float64 `json:"duration"`
	IsLive      bool    `json:"is_live"`
	LiveStatus  string  `json:"live_status"`
	URL         string  `json:"url"`
	WebpageURL  string  `json:"webpage_url"`
	OriginalURL string  `json:"original_url"`
	Extractor   string  `json:"extractor_key"`
	// Entries are a playlist's items; nil for a single video.
	Entries []Info `json:"entries"`
	// List is the link of a playlist that the looked-up link named
	// besides its video, which the lookup didn't expand; "" if none.
	List string `json:"-"`
}

// IsPlaylist reports whether the link is a playlist.
func (i Info) IsPlaylist() bool { return i.Type == "playlist" || i.Entries != nil }

// Live reports whether the link is live audio that plays without end.
func (i Info) Live() bool { return i.IsLive || i.LiveStatus == "is_live" }

// Upcoming reports whether the link is a live stream yet to start.
func (i Info) Upcoming() bool { return i.LiveStatus == "is_upcoming" }

// Duration is how long the item is; 0 if unknown or live.
func (i Info) Duration() time.Duration {
	return time.Duration(i.Seconds * float64(time.Second)).Round(time.Millisecond)
}

// Artist is who the item is by, as well as yt-dlp knows.
func (i Info) Artist() string {
	for _, s := range []string{i.ArtistName, i.Creator, i.Uploader, i.Channel} {
		if s != "" {
			return s
		}
	}
	return ""
}

// Link is the item's own page: its canonical link, which a playlist entry
// read flat has in url.
func (i Info) Link() string {
	for _, s := range []string{i.WebpageURL, i.URL, i.OriginalURL} {
		if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
			return s
		}
	}
	return ""
}

// Info reads what link holds through proxy, without downloading media.
//
// A link that names a video and a list is the video (ADR-0005): yt-dlp is
// told --no-playlist, and Info.List names the list so that a reply can say
// how to queue all of it. A playlist expands only from a playlist link. A
// Mix never expands: with a video it is the video, without one Info
// refuses it with ErrMix before running yt-dlp.
func (p Program) Info(ctx context.Context, link, proxy string) (Info, error) {
	list := playlistOf(link)
	if y, ok := readYouTube(link); ok && y.mix() {
		if y.video == "" {
			return Info{}, ErrMix
		}
		link = y.withoutList()
	}
	args, done, err := p.common(proxy)
	if err != nil {
		return Info{}, err
	}
	defer done()
	out, err := p.run(ctx, append(args, "-J", "--flat-playlist", "--no-playlist", "--", link), proxy)
	if err != nil {
		return Info{}, err
	}
	var info Info
	if err := json.Unmarshal(out, &info); err != nil {
		return Info{}, fmt.Errorf("yt-dlp: read its report: %w", err)
	}
	if info.isMix() {
		return Info{}, ErrMix
	}
	if !info.IsPlaylist() {
		info.List = list
	}
	return info, nil
}

// Download downloads link's best audio, as it is offered, into the file
// at dst through proxy. The file's modification time is when it was
// written, not the upload's.
func (p Program) Download(ctx context.Context, link, proxy, dst string) error {
	args, done, err := p.common(proxy)
	if err != nil {
		return err
	}
	defer done()
	args = append(args, "--no-playlist", "--no-mtime", "--no-part", "--force-overwrites",
		"-f", "bestaudio/best", "-o", dst, "--", link)
	_, err = p.run(ctx, args, proxy)
	return err
}

// Pipe streams link's audio, as it is offered, through proxy, until the
// stream ends or the returned reader is closed. It is for live audio,
// which is never kept. yt-dlp hands live HLS to FFmpeg, which can't use a
// SOCKS proxy, so a SOCKS proxy is given to the run as an HTTP one on
// loopback that leads into it.
func (p Program) Pipe(ctx context.Context, link, proxy string) (io.ReadCloser, error) {
	stop := func() {}
	if isSOCKS(proxy) {
		b, err := startBridge(ctx, proxy)
		if err != nil {
			return nil, err
		}
		proxy, stop = b.URL(), b.Close
	}
	args, cleanup, err := p.common(proxy)
	if err != nil {
		stop()
		return nil, err
	}
	done := func() {
		cleanup()
		stop()
	}
	ctx, cancel := context.WithCancel(ctx)
	args = append(args, "--no-playlist", "--no-part", "-f", "bestaudio/best", "-o", "-", "--", link)
	cmd := exec.CommandContext(ctx, p.path(), args...)
	stderr := &tail{}
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		done()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		done()
		return nil, fmt.Errorf("start yt-dlp: %w", err)
	}
	return &pipe{cmd: cmd, cancel: cancel, out: out, stderr: stderr, proxy: proxy, done: done}, nil
}

type pipe struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	out    io.Reader
	stderr *tail
	proxy  string
	// done removes the run's copy of the cookies.
	done func()
	once sync.Once
	err  error
}

func (p *pipe) Read(b []byte) (int, error) {
	n, err := p.out.Read(b)
	if errors.Is(err, io.EOF) {
		if werr := p.wait(); werr != nil {
			return n, failure(werr, p.stderr.String(), p.proxy)
		}
	}
	return n, err
}

func (p *pipe) Close() error {
	p.cancel()
	_ = p.wait()
	return nil
}

func (p *pipe) wait() error {
	p.once.Do(func() {
		p.err = p.cmd.Wait()
		p.done()
	})
	return p.err
}

// run runs yt-dlp with args and returns its standard output.
func (p Program) run(ctx context.Context, args []string, proxy string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, p.path(), args...)
	var stdout bytes.Buffer
	stderr := &tail{}
	cmd.Stdout, cmd.Stderr = &stdout, stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, failure(err, stderr.String(), proxy)
	}
	return stdout.Bytes(), nil
}

// failure is a failed run's error: yt-dlp's last error line, if it wrote
// one. The proxy, whose URL holds an Egress lease's token, is never named:
// the error may be shown in chat.
func failure(err error, stderr, proxy string) error {
	var last string
	for line := range strings.Lines(stderr) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "WARNING:") {
			last = line
		}
	}
	if last == "" {
		return fmt.Errorf("yt-dlp: %w", err)
	}
	if proxy != "" {
		last = strings.ReplaceAll(last, proxy, "the egress")
	}
	return errors.New(strings.TrimPrefix(last, "ERROR: "))
}

// tailMax is how much of yt-dlp's standard error a tail keeps.
const tailMax = 8 << 10

// tail keeps the end of what is written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if n := len(t.buf) - tailMax; n > 0 {
		t.buf = t.buf[n:]
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
