// Package voicetest is a Voice platform in memory, for tests of the code
// above the voice seam.
package voicetest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// Platform is a fake voice.Platform. Its Voice server has the channels in
// Channels; the first is the default channel.
type Platform struct {
	// Channels are the server's channels. Set it before the first Connect.
	Channels []voice.Channel
	// Refuse, if set, is asked before each Connect; an error it returns
	// fails that attempt.
	Refuse func(cfg voice.Config) error
	// Unreachable makes Connect wait until its context ends, as for a
	// server that never answers.
	Unreachable atomic.Bool

	mu       sync.Mutex
	ids      int
	attempts []Attempt
	sessions []*Session
}

// Attempt is one call of Connect.
type Attempt struct {
	Config voice.Config
	At     time.Time
	Err    error
}

// NewIdentity returns a new identity, numbered.
func (p *Platform) NewIdentity(context.Context) (voice.Identity, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ids++
	return voice.Identity{Secret: fmt.Sprintf("secret-%d", p.ids), Public: fmt.Sprintf("uid-%d", p.ids)}, nil
}

// Connect connects unless Refuse says no.
func (p *Platform) Connect(ctx context.Context, cfg voice.Config) (voice.Session, error) {
	if p.Unreachable.Load() {
		<-ctx.Done()
	}
	err := ctx.Err()
	if err == nil && p.Refuse != nil {
		err = p.Refuse(cfg)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.attempts = append(p.attempts, Attempt{Config: cfg, At: time.Now(), Err: err})
	if err != nil {
		return nil, err
	}
	s := &Session{p: p, cfg: cfg, done: make(chan struct{}), messages: make(chan voice.Message, 16)}
	if len(p.Channels) > 0 {
		s.channel = p.Channels[0]
	}
	for _, ch := range p.Channels {
		if (cfg.ChannelID != "" && ch.ID == cfg.ChannelID) || (cfg.ChannelID == "" && cfg.Channel != "" && ch.Path == cfg.Channel) {
			s.channel = ch
		}
	}
	p.sessions = append(p.sessions, s)
	return s, nil
}

// Attempts returns every Connect call so far.
func (p *Platform) Attempts() []Attempt {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Attempt(nil), p.attempts...)
}

// Sessions returns every Session made so far, ended or not.
func (p *Platform) Sessions() []*Session {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]*Session(nil), p.sessions...)
}

// Live returns the Sessions that haven't ended.
func (p *Platform) Live() []*Session {
	var out []*Session
	for _, s := range p.Sessions() {
		if !s.Ended() {
			out = append(out, s)
		}
	}
	return out
}

// Session is a fake voice.Session.
type Session struct {
	p    *Platform
	cfg  voice.Config
	done chan struct{}

	mu           sync.Mutex
	channel      voice.Channel
	err          error
	ended        bool
	disconnected bool

	audio       audiotest.Sink
	messages    chan voice.Message
	replies     []Reply
	said        []string
	description string
}

// Reply is an answer a Session sent.
type Reply struct {
	To   voice.Message
	Text string
}

// Say delivers m to the Session as if someone on the Voice server sent it.
// It does nothing once the Session has ended.
func (s *Session) Say(m voice.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ended {
		s.messages <- m
	}
}

func (s *Session) Messages() <-chan voice.Message { return s.messages }

func (s *Session) Reply(_ context.Context, m voice.Message, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return errors.New("voicetest: not connected")
	}
	s.replies = append(s.replies, Reply{To: m, Text: text})
	return nil
}

func (s *Session) SendChannelMessage(_ context.Context, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return errors.New("voicetest: not connected")
	}
	s.said = append(s.said, text)
	return nil
}

// Said returns what the Session said in its channel, other than replies.
func (s *Session) Said() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.said...)
}

func (s *Session) SetDescription(_ context.Context, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return errors.New("voicetest: not connected")
	}
	s.description = text
	return nil
}

// Description returns the Session's description.
func (s *Session) Description() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.description
}

// Replies returns the answers the Session has sent.
func (s *Session) Replies() []Reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Reply(nil), s.replies...)
}

// Config is what the Session connected with.
func (s *Session) Config() voice.Config { return s.cfg }

func (s *Session) Channel() voice.Channel {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.channel
}

func (s *Session) Channels() []voice.Channel {
	return append([]voice.Channel(nil), s.p.Channels...)
}

func (s *Session) Move(_ context.Context, channelID, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return errors.New("voicetest: not connected")
	}
	for _, ch := range s.p.Channels {
		if ch.ID == channelID {
			s.channel = ch
			return nil
		}
	}
	return fmt.Errorf("voicetest: no channel %q", channelID)
}

func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *Session) Disconnect(context.Context) error {
	s.end(nil, true)
	return nil
}

// SendOpus records the frame; it fails once the Session has ended.
func (s *Session) SendOpus(frame []byte) error {
	if s.Ended() {
		return errors.New("voicetest: not connected")
	}
	return s.audio.SendOpus(frame)
}

// Audio returns the audio frames the Session has sent, with when.
func (s *Session) Audio() []audiotest.Frame { return s.audio.Audio() }

// Drop ends the Session from the server's side, with err as the cause.
func (s *Session) Drop(err error) { s.end(err, false) }

func (s *Session) end(err error, clean bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	s.ended, s.err, s.disconnected = true, err, clean
	close(s.done)
	close(s.messages)
}

// Ended reports whether the Session has ended.
func (s *Session) Ended() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended
}

// Disconnected reports whether the Session ended through Disconnect, so the
// server saw it leave.
func (s *Session) Disconnected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.disconnected
}
