package fluxer

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/invaliduser231/fluxer-go"
)

const (
	// opPresence is the gateway command for the bot account's presence, of
	// which the custom status is a part.
	opPresence = 3
	// statusMax is the longest custom status, in UTF-16 units.
	statusMax = 128
	// statusSpacing is the least time between two custom statuses. Fluxer
	// drops those beyond five in 20 seconds without a word: this leaves one
	// to clear it at the end.
	statusSpacing = 5 * time.Second
	// statusTimeout bounds sending one, and clearTimeout doing so when the
	// Session ends.
	statusTimeout = 10 * time.Second
	clearTimeout  = 2 * time.Second
)

func (s *session) SendChannelMessage(ctx context.Context, text string) error {
	return s.write(ctx, s.place.channel(), oneLine(text))
}

// SetDescription shows text as the bot account's custom status, soon: Fluxer
// has no descriptions, and limits how often a status may change.
func (s *session) SetDescription(_ context.Context, text string) error {
	if s.ended() {
		return errNotConnected
	}
	s.status.set(text)
	return nil
}

// customStatus is what the bot account shows as its custom status. It has one
// for all its communities.
type customStatus struct {
	send func(ctx context.Context, op int, d any) error
	log  *slog.Logger
	// wake has a value while there may be something to send.
	wake chan struct{}

	// sending is held while a status is sent, so that none overtakes the
	// last one.
	sending sync.Mutex

	mu sync.Mutex
	// wanted is the text to show, "" for none, and sent what Fluxer was told
	// last.
	wanted, sent string
	// unsure is set while Fluxer may not have got the last one.
	unsure bool
	// over is set once the Session ends: nothing is shown any more.
	over bool
}

func newCustomStatus(gateway *fluxer.Session, log *slog.Logger) *customStatus {
	return &customStatus{send: gateway.Send, log: log, wake: make(chan struct{}, 1)}
}

// listen sends the status again when the gateway connection is back.
func (c *customStatus) listen(r *fluxer.Router) {
	fluxer.On(r, func(*fluxer.Resumed) {
		c.mu.Lock()
		c.unsure = c.unsure || c.sent != "" || c.wanted != ""
		c.mu.Unlock()
		wake(c.wake)
	})
}

func (c *customStatus) set(text string) {
	c.mu.Lock()
	if !c.over {
		c.wanted = shorten(oneLine(text), statusMax)
	}
	c.mu.Unlock()
	wake(c.wake)
}

// run sends each status, or the latest of several that come quickly, until
// done is closed.
func (c *customStatus) run(done <-chan struct{}) {
	for {
		select {
		case <-c.wake:
		case <-done:
			return
		}
		if !c.sendWanted(statusTimeout) {
			continue
		}
		select {
		case <-time.After(statusSpacing):
		case <-done:
			return
		}
	}
}

// clear takes the status away for good, as the Session ends.
func (c *customStatus) clear() {
	c.mu.Lock()
	c.wanted, c.over = "", true
	c.mu.Unlock()
	c.sendWanted(clearTimeout)
}

// sendWanted sends the status that is wanted, unless Fluxer has it. It
// reports whether it tried. What can't be sent is sent once the gateway
// connection is back.
func (c *customStatus) sendWanted(timeout time.Duration) bool {
	c.sending.Lock()
	defer c.sending.Unlock()
	c.mu.Lock()
	text := c.wanted
	if text == c.sent && !c.unsure {
		c.mu.Unlock()
		return false
	}
	c.sent, c.unsure = text, false
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// The library's own UpdateStatus leaves a status that is nil out, and
	// Fluxer then keeps the one there is.
	var custom any
	if text != "" {
		custom = fluxer.CustomStatus{Text: &text}
	}
	err := c.send(ctx, opPresence, map[string]any{
		"status": fluxer.StatusOnline, "afk": false, "mobile": false, "custom_status": custom,
	})
	if err != nil {
		c.mu.Lock()
		c.unsure = true
		c.mu.Unlock()
		c.log.Debug("couldn't set the custom status yet", "err", err)
	}
	return true
}

// wake puts a value in ch unless one waits there.
func wake(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// oneLine writes text on one line, with single spaces.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// shorten cuts text to at most limit UTF-16 units, the unit Fluxer counts in.
func shorten(text string, limit int) string {
	size, end := 0, 0
	for i, r := range text {
		size += utf16.RuneLen(r)
		if size > limit {
			return strings.TrimSpace(text[:end]) + "…"
		}
		if size < limit {
			// There is room for the ellipsis after it.
			end = i + len(string(r))
		}
	}
	return text
}
