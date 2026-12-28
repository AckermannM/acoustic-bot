package fluxer_test

import (
	"bytes"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/fluxer"
	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
)

// logged is what was written to it, from any goroutine.
type logged struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logged) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logged) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// LiveKit's SDK logs a failed join with its whole request, token included,
// unless it is given another logger.
func TestNoTokenReachesTheLogWhenLiveKitRefusesTheJoin(t *testing.T) {
	var asked atomic.Int32
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		http.Error(w, "no", http.StatusUnauthorized)
	}))
	defer refusing.Close()
	s := newServer(t)
	s.SetVoiceEndpoint(refusing.URL + "/livekit")

	// Everything that ends up on stderr: both default loggers, and stderr
	// itself.
	var out logged
	stderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	log.SetOutput(&out)
	oldDefault := slog.Default()
	copied := make(chan struct{})
	go func() { defer close(copied); _, _ = io.Copy(&out, r) }()
	restored := false
	restore := func() {
		if restored {
			return
		}
		restored = true
		os.Stderr = stderr
		slog.SetDefault(oldDefault)
		log.SetOutput(stderr)
		_ = w.Close()
		<-copied
	}
	defer restore()

	_, err = fluxer.Platform{Log: slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))}.
		Connect(t.Context(), config(s))
	restore()
	if err == nil {
		t.Fatal("the join succeeded")
	}
	if asked.Load() < 2 {
		t.Fatalf("LiveKit was asked %d times, want the join and the check of why it failed", asked.Load())
	}
	for name, text := range map[string]string{"log": out.String(), "error": err.Error()} {
		for _, token := range []string{fluxerfake.VoiceTokenPrefix, fluxerfake.Token} {
			if strings.Contains(text, token) {
				t.Errorf("the %s holds a token: %s", name, text)
			}
		}
	}
}
