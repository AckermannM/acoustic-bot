package ytdlp_test

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// socksServer is a SOCKS5 proxy (username/password, CONNECT only) that
// counts the connections it carries.
func socksServer(t *testing.T) (proxyURL string, carried *atomic.Int64) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	carried = &atomic.Int64{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serveSOCKS(c, carried)
		}
	}()
	return "socks5://lease:secret@" + ln.Addr().String(), carried
}

func serveSOCKS(c net.Conn, carried *atomic.Int64) {
	defer c.Close()
	r := bufio.NewReader(c)
	read := func(n int) []byte {
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return nil
		}
		return b
	}
	// Greeting: version and methods; pick username/password.
	h := read(2)
	if h == nil || read(int(h[1])) == nil {
		return
	}
	_, _ = c.Write([]byte{5, 2})
	// Username and password: any will do.
	h = read(2)
	if h == nil || read(int(h[1])) == nil {
		return
	}
	pl := read(1)
	if pl == nil || read(int(pl[0])) == nil {
		return
	}
	_, _ = c.Write([]byte{1, 0})
	// Request: CONNECT to an IPv4 address or a name.
	h = read(4)
	if h == nil {
		return
	}
	var host string
	switch h[3] {
	case 1:
		host = net.IP(read(4)).String()
	case 3:
		host = string(read(int(read(1)[0])))
	default:
		return
	}
	p := read(2)
	if p == nil {
		return
	}
	dst, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", net.JoinHostPort(host, strconv.Itoa(int(p[0])<<8|int(p[1]))))
	if err != nil {
		_, _ = c.Write([]byte{5, 4, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer dst.Close()
	carried.Add(1)
	_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	go func() { _, _ = io.Copy(dst, r) }()
	_, _ = io.Copy(c, dst)
}

// FFmpeg, which yt-dlp hands live HLS to, can't use a SOCKS proxy: a live
// run gets an HTTP proxy that carries its requests through the Egress.
func TestPipeGivesLiveRunsAnHTTPProxyThatLeavesThroughTheEgress(t *testing.T) {
	socks, carried := socksServer(t)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "segment")
	}))
	defer origin.Close()
	goFile := filepath.Join(t.TempDir(), "go")
	p, argsFile := fakeYTDLP(t, "while [ ! -e "+goFile+" ]; do sleep 0.02; done; printf live")
	rc, err := p.Pipe(t.Context(), "https://www.youtube.com/watch?v=live", socks)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()

	var args []string
	waitUntil(t, func() bool {
		b, _ := os.ReadFile(argsFile)
		args = strings.Split(strings.TrimSpace(string(b)), "\n")
		return slices.Contains(args, "--")
	})
	i := slices.Index(args, "--proxy")
	if i < 0 || !strings.HasPrefix(args[i+1], "http://") || strings.Contains(strings.Join(args, " "), "socks5") {
		t.Fatalf("args = %q, want an HTTP proxy and no SOCKS one", args)
	}
	proxyURL, err := url.Parse(args[i+1])
	if err != nil {
		t.Fatal(err)
	}

	// A request through the HTTP proxy reaches the origin via the Egress.
	res, err := get(t, &http.Transport{Proxy: http.ProxyURL(proxyURL)}, origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "segment" || carried.Load() == 0 {
		t.Errorf("got %q, carried %d connections through the egress", body, carried.Load())
	}

	// Without its credentials the proxy asks for them, as FFmpeg expects.
	anon := *proxyURL
	anon.User = nil
	res, err = get(t, &http.Transport{Proxy: http.ProxyURL(&anon)}, origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusProxyAuthRequired || !strings.HasPrefix(res.Header.Get("Proxy-Authenticate"), "Basic") {
		t.Errorf("anonymous request: %s %q", res.Status, res.Header.Get("Proxy-Authenticate"))
	}

	if err := os.WriteFile(goFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(rc)
	if err != nil || string(b) != "live" {
		t.Errorf("piped %q, %v", b, err)
	}
}

// An HTTPS origin is reached through a CONNECT tunnel via the Egress.
func TestTheLiveProxyTunnelsHTTPSThroughTheEgress(t *testing.T) {
	socks, carried := socksServer(t)
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "secure segment")
	}))
	defer origin.Close()
	goFile := filepath.Join(t.TempDir(), "go")
	p, argsFile := fakeYTDLP(t, "while [ ! -e "+goFile+" ]; do sleep 0.02; done")
	rc, err := p.Pipe(t.Context(), "https://www.youtube.com/watch?v=live", socks)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	var args []string
	waitUntil(t, func() bool {
		b, _ := os.ReadFile(argsFile)
		args = strings.Split(strings.TrimSpace(string(b)), "\n")
		return slices.Contains(args, "--")
	})
	proxyURL, err := url.Parse(args[slices.Index(args, "--proxy")+1])
	if err != nil {
		t.Fatal(err)
	}
	tr := origin.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyURL(proxyURL)
	res, err := get(t, tr, origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "secure segment" || carried.Load() == 0 {
		t.Errorf("got %q, carried %d connections through the egress", body, carried.Load())
	}
	_ = os.WriteFile(goFile, nil, 0o600)
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func get(t *testing.T, tr *http.Transport, link string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, link, nil)
	if err != nil {
		t.Fatal(err)
	}
	return (&http.Client{Transport: tr}).Do(req)
}
