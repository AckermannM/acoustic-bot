package fluxer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/invaliduser231/fluxer-go"
	fluxervoice "github.com/invaliduser231/fluxer-go/voice"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

// said is an error in words of the adapter's own. What it wraps may repeat
// whatever a server sent: a page of any size, or an answer from inside the
// Host's network, where a User's address or its discovery document can point.
// So the message leaves that out, and only errors.Is and errors.As find it.
type said struct {
	words string
	cause error
}

func (e *said) Error() string { return e.words }
func (e *said) Unwrap() error { return e.cause }

// say is an error in those words alone.
func say(words string) error { return &said{words: words} }

// explain puts an error of the libraries in words of our own, for Users and
// the Instance's log. One of ours stays as it is.
func explain(err error) error {
	if _, ours := errors.AsType[*said](err); err == nil || ours || voice.Permanent(err) {
		return err
	}
	return &said{words: wordsFor(err), cause: err}
}

func wordsFor(err error) string {
	if refused, ok := errors.AsType[*fluxer.APIError](err); ok {
		return "the installation answered with " + statusOf(refused)
	}
	var (
		timeout    net.Error
		connection *url.Error
		syntax     *json.SyntaxError
		mistyped   *json.UnmarshalTypeError
	)
	switch {
	case errors.Is(err, context.Canceled):
		return "it was cancelled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "the installation didn't answer in time"
	case errors.As(err, &connection):
		return "the installation can't be reached"
	case errors.As(err, &syntax), errors.As(err, &mistyped):
		return "the installation didn't answer as Fluxer does"
	case errors.Is(err, fluxer.ErrNotConnected), errors.Is(err, fluxervoice.ErrClosed):
		return "the connection to the installation is down"
	case errors.Is(err, fluxervoice.ErrTimeout):
		return errTooSlow.Error()
	}
	return "the connection to the installation failed"
}

// statusOf names an answer of the API by its status and Fluxer's code for it.
func statusOf(e *fluxer.APIError) string {
	if code := codeOf(e.Code); code != "" {
		return fmt.Sprintf("status %d (%s)", e.Status, code)
	}
	return fmt.Sprintf("status %d", e.Status)
}

// errorCode is what Fluxer's error codes look like.
var errorCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// codeOf returns an error code from an answer, or "" if it isn't one.
func codeOf(code string) string {
	if errorCode.MatchString(code) {
		return code
	}
	return ""
}

// explainDiscovery is explain for reading the discovery document.
func explainDiscovery(err error) error {
	// These name only the User's address and a status.
	if text, ok := strings.CutPrefix(err.Error(), "fluxer: "); ok {
		return &said{words: text, cause: err}
	}
	return explain(err)
}

// explainRoom is explain for joining a room.
func explainRoom(err error) error {
	words := "Fluxer's media server can't be reached or didn't let the bot in"
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, lksdk.ErrConnectionTimeout) {
		words = "the connection to Fluxer's media server didn't come up in time"
	}
	return &said{words: words, cause: err}
}

// maxLogged is the longest text the adapter logs of an error, in bytes.
const maxLogged = 500

// shortErrors is a log handler that cuts errors off: the libraries', which it
// logs in full for whoever runs the Host, can be as long as an answer.
type shortErrors struct{ slog.Handler }

func (h shortErrors) Handle(ctx context.Context, r slog.Record) error {
	short := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		if err, ok := a.Value.Any().(error); ok {
			a.Value = slog.StringValue(cut(err.Error(), maxLogged))
		}
		short.AddAttrs(a)
		return true
	})
	return h.Handler.Handle(ctx, short)
}

func (h shortErrors) WithAttrs(attrs []slog.Attr) slog.Handler {
	return shortErrors{h.Handler.WithAttrs(attrs)}
}

func (h shortErrors) WithGroup(name string) slog.Handler {
	return shortErrors{h.Handler.WithGroup(name)}
}

// cut shortens text to at most limit bytes and an ellipsis.
func cut(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "…"
}
