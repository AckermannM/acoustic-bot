package ytdlp_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// fakeYTDLP writes a yt-dlp stand-in into a temporary directory: it saves
// its arguments, one per line, to args and runs body.
func fakeYTDLP(t *testing.T, body string) (ytdlp.Program, string) {
	t.Helper()
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	script := "#!/bin/sh\nfor a in \"$@\"; do echo \"$a\" >> " + args + "; done\n" + body + "\n"
	path := filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return ytdlp.Program{Path: path}, args
}

func readArgs(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// hasPair reports whether args holds flag directly followed by value.
func hasPair(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

const video = `{"_type":"video","id":"abc","title":"Song","uploader":"Uploader","artist":"Artist","duration":215.4,` +
	`"live_status":"not_live","webpage_url":"https://www.youtube.com/watch?v=abc","extractor_key":"Youtube"}`

func TestInfoReadsAVideoThroughTheProxyWithoutDownloading(t *testing.T) {
	p, argsFile := fakeYTDLP(t, "echo '"+video+"'")
	info, err := p.Info(t.Context(), "https://youtu.be/abc", "socks5://u:p@127.0.0.1:1080")
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "Song" || info.Artist() != "Artist" || info.Duration() != 215400*time.Millisecond ||
		info.Live() || info.IsPlaylist() || info.Link() != "https://www.youtube.com/watch?v=abc" {
		t.Errorf("info = %+v", info)
	}
	args := readArgs(t, argsFile)
	if !hasPair(args, "--proxy", "socks5://u:p@127.0.0.1:1080") {
		t.Errorf("args = %q, want the proxy", args)
	}
	for _, want := range []string{"--ignore-config", "-J", "--flat-playlist"} {
		if !strings.Contains(strings.Join(args, " "), want) {
			t.Errorf("args = %q, want %s", args, want)
		}
	}
	if args[len(args)-2] != "--" || args[len(args)-1] != "https://youtu.be/abc" {
		t.Errorf("args = %q, want the link last, after --", args)
	}
}

func TestInfoWithoutAProxyGoesDirect(t *testing.T) {
	p, argsFile := fakeYTDLP(t, "echo '"+video+"'")
	if _, err := p.Info(t.Context(), "https://youtu.be/abc", ""); err != nil {
		t.Fatal(err)
	}
	if args := readArgs(t, argsFile); !hasPair(args, "--proxy", "") {
		t.Errorf("args = %q, want --proxy \"\" so no configured proxy applies", args)
	}
}

func TestInfoReadsAPlaylistsEntries(t *testing.T) {
	p, _ := fakeYTDLP(t, `echo '{"_type":"playlist","title":"Mix","entries":[`+
		`{"url":"https://www.youtube.com/watch?v=a","title":"A","duration":60},`+
		`{"url":"https://www.youtube.com/watch?v=b","title":"B","live_status":"is_live"}]}'`)
	info, err := p.Info(t.Context(), "https://www.youtube.com/playlist?list=x", "")
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsPlaylist() || len(info.Entries) != 2 {
		t.Fatalf("info = %+v, want a playlist of 2", info)
	}
	a, b := info.Entries[0], info.Entries[1]
	if a.Link() != "https://www.youtube.com/watch?v=a" || a.Title != "A" || a.Duration() != time.Minute || a.Live() {
		t.Errorf("entry a = %+v", a)
	}
	if !b.Live() {
		t.Errorf("entry b = %+v, want live", b)
	}
}

func TestAFailingRunReportsYTDLPsLastErrorLine(t *testing.T) {
	p, _ := fakeYTDLP(t, "echo 'WARNING: x' >&2; echo 'ERROR: [youtube] abc: Video unavailable' >&2; exit 1")
	_, err := p.Info(t.Context(), "https://youtu.be/abc", "")
	if err == nil || !strings.Contains(err.Error(), "Video unavailable") {
		t.Errorf("err = %v, want yt-dlp's error", err)
	}
}

func TestAnErrorNeverNamesTheProxy(t *testing.T) {
	proxy := "socks5://acoustic:secret-token@127.0.0.1:1080"
	p, _ := fakeYTDLP(t, "echo 'ERROR: Unable to connect to proxy "+proxy+"' >&2; exit 1")
	_, err := p.Info(t.Context(), "https://youtu.be/abc", proxy)
	if err == nil || strings.Contains(err.Error(), "secret-token") || !strings.Contains(err.Error(), "Unable to connect") {
		t.Errorf("err = %v, want yt-dlp's error without the proxy", err)
	}
}

func TestDownloadWritesTheBestAudioToTheFileThroughTheProxy(t *testing.T) {
	// The stand-in writes "audio" to the file after -o.
	p, argsFile := fakeYTDLP(t, `while [ "$1" != "-o" ]; do shift; done; printf audio > "$2"`)
	dst := filepath.Join(t.TempDir(), "out")
	if err := p.Download(t.Context(), "https://www.youtube.com/watch?v=abc", "socks5://egress", dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "audio" {
		t.Errorf("file = %q", b)
	}
	args := readArgs(t, argsFile)
	if !hasPair(args, "--proxy", "socks5://egress") || !hasPair(args, "-f", "bestaudio/best") || !hasPair(args, "-o", dst) {
		t.Errorf("args = %q", args)
	}
	for _, want := range []string{"--no-playlist", "--no-mtime"} {
		if !strings.Contains(strings.Join(args, " "), want) {
			t.Errorf("args = %q, want %s", args, want)
		}
	}
}

func TestPipeStreamsTheAudioThroughTheProxy(t *testing.T) {
	p, argsFile := fakeYTDLP(t, "printf live")
	rc, err := p.Pipe(t.Context(), "https://www.youtube.com/watch?v=live", "socks5://egress")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}
	if string(b) != "live" {
		t.Errorf("piped %q", b)
	}
	if args := readArgs(t, argsFile); !hasPair(args, "--proxy", "socks5://egress") || !hasPair(args, "-o", "-") {
		t.Errorf("args = %q", args)
	}
}

func TestWithoutCookiesNoRunPassesAny(t *testing.T) {
	p, argsFile := fakeYTDLP(t, "echo '"+video+"'")
	p.Cookies = ytdlp.Cookies{Path: filepath.Join(t.TempDir(), "cookies.txt")}
	if _, err := p.Info(t.Context(), "https://youtu.be/abc", ""); err != nil {
		t.Fatal(err)
	}
	if args := readArgs(t, argsFile); strings.Contains(strings.Join(args, " "), "--cookies") {
		t.Errorf("args = %q, want no cookies while none are set", args)
	}
}

func TestSavedCookiesGoToEveryRunAsACopyYTDLPCantChange(t *testing.T) {
	// The stand-in keeps the cookies it was given, then overwrites them,
	// as yt-dlp saves cookies back.
	p, argsFile := fakeYTDLP(t, `seen="$(dirname "$0")/seen"; while [ "$1" != "--cookies" ]; do shift; done; `+
		`cat "$2" > "$seen"; echo changed > "$2"; echo '`+video+`'`)
	jar := ytdlp.Cookies{Path: filepath.Join(t.TempDir(), "cookies.txt")}
	if jar.Set() {
		t.Fatal("cookies are set before any were saved")
	}
	const text = "# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t0\tSID\tthrowaway\n"
	if err := jar.Save(text); err != nil {
		t.Fatal(err)
	}
	if !jar.Set() {
		t.Fatal("cookies aren't set after saving them")
	}
	p.Cookies = jar
	if _, err := p.Info(t.Context(), "https://youtu.be/abc", ""); err != nil {
		t.Fatal(err)
	}
	args := readArgs(t, argsFile)
	seen, err := os.ReadFile(filepath.Join(filepath.Dir(argsFile), "seen"))
	if err != nil {
		t.Fatalf("yt-dlp got no --cookies: args = %q", args)
	}
	if string(seen) != text {
		t.Errorf("yt-dlp read cookies %q, want %q", seen, text)
	}
	if b, _ := os.ReadFile(jar.Path); string(b) != text {
		t.Errorf("saved cookies = %q after a run, want them unchanged", b)
	}
	if hasPair(args, "--cookies", jar.Path) {
		t.Error("yt-dlp got the saved cookie file itself, which it writes back to")
	}
	if err := jar.Clear(); err != nil {
		t.Fatal(err)
	}
	if jar.Set() {
		t.Error("cookies are still set after Clear")
	}
}

func TestSavingEmptyCookiesIsRefused(t *testing.T) {
	jar := ytdlp.Cookies{Path: filepath.Join(t.TempDir(), "cookies.txt")}
	if err := jar.Save("  \n"); err == nil {
		t.Error("saved empty cookies")
	}
}
