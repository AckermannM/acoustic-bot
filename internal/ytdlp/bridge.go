package ytdlp

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

// bridge is an HTTP proxy on loopback that carries every request through
// a SOCKS5 proxy. yt-dlp hands live HLS to FFmpeg whatever downloader it
// is told to use, and FFmpeg can't speak SOCKS, only HTTP proxies; the
// bridge lets live audio leave through the Egress too.
type bridge struct {
	srv  *http.Server
	ln   net.Listener
	user string
	pass string
	dial proxy.ContextDialer
	// ctx ends with Close, and with it the tunnels the bridge carries.
	ctx  context.Context
	stop context.CancelFunc
}

// isSOCKS reports whether proxyURL is a SOCKS proxy.
func isSOCKS(proxyURL string) bool {
	return strings.HasPrefix(proxyURL, "socks5://") || strings.HasPrefix(proxyURL, "socks5h://")
}

// startBridge starts a bridge to the SOCKS5 proxy at socksURL. Close it
// once the run that uses it has ended.
func startBridge(ctx context.Context, socksURL string) (*bridge, error) {
	u, err := url.Parse(socksURL)
	if err != nil {
		return nil, fmt.Errorf("proxy: %w", err)
	}
	d, err := proxy.FromURL(u, proxy.Direct)
	if err != nil {
		return nil, fmt.Errorf("proxy: %w", err)
	}
	cd, ok := d.(proxy.ContextDialer)
	if !ok {
		return nil, errors.New("proxy: no context dialer")
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.WithoutCancel(ctx))
	b := &bridge{ln: ln, user: "acoustic", pass: rand.Text(), dial: cd, ctx: ctx, stop: stop}
	b.srv = &http.Server{Handler: b, ReadHeaderTimeout: 30 * time.Second}
	go func() { _ = b.srv.Serve(ln) }()
	return b, nil
}

// URL is the bridge's proxy URL, with the credentials it asks for.
func (b *bridge) URL() string {
	return (&url.URL{Scheme: "http", User: url.UserPassword(b.user, b.pass), Host: b.ln.Addr().String()}).String()
}

// Close stops the bridge and ends the connections it carries.
func (b *bridge) Close() {
	b.stop()
	_ = b.srv.Close()
}

func (b *bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !b.authorized(r) {
		w.Header().Set("Proxy-Authenticate", `Basic realm="acoustic"`)
		http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
		return
	}
	if r.Method == http.MethodConnect {
		b.connect(w, r)
		return
	}
	if r.URL.Host == "" {
		http.Error(w, "not a proxy request", http.StatusBadRequest)
		return
	}
	rp := &httputil.ReverseProxy{
		Rewrite:   func(pr *httputil.ProxyRequest) { pr.Out.URL = pr.In.URL; pr.Out.Host = pr.In.Host },
		Transport: &http.Transport{DialContext: b.dial.DialContext, Proxy: nil},
	}
	rp.ServeHTTP(w, r)
}

func (b *bridge) authorized(r *http.Request) bool {
	h, ok := strings.CutPrefix(r.Header.Get("Proxy-Authorization"), "Basic ")
	if !ok {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(h)
	if err != nil {
		return false
	}
	want := b.user + ":" + b.pass
	return subtle.ConstantTimeCompare(raw, []byte(want)) == 1
}

// connect tunnels a CONNECT request to its destination.
func (b *bridge) connect(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	dst, err := b.dial.DialContext(ctx, "tcp", r.Host)
	cancel()
	if err != nil {
		http.Error(w, "can't reach "+r.Host, http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		dst.Close()
		http.Error(w, "can't tunnel", http.StatusInternalServerError)
		return
	}
	c, rw, err := hj.Hijack()
	if err != nil {
		dst.Close()
		return
	}
	if _, err := io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		c.Close()
		dst.Close()
		return
	}
	b.tunnel(c, rw.Reader, dst)
}

// tunnel copies both ways between the client c, whose unread bytes are
// in r, and dst until either side ends or the bridge closes.
func (b *bridge) tunnel(c net.Conn, r *bufio.Reader, dst net.Conn) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(dst, r); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, dst); done <- struct{}{} }()
	left := 2
	select {
	case <-done:
		left--
	case <-b.ctx.Done():
	}
	c.Close()
	dst.Close()
	for ; left > 0; left-- {
		<-done
	}
}
