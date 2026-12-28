// Package voicetest is a Voice platform in memory, for tests of the code
// above the voice seam.
package voicetest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// Platform is a fake voice.Platform. Its Voice server has the channels in
// Channels; the first is the default channel. It stands in for whichever
// Voice platform it is registered as in voice.Platforms: a Host with several
// has one Platform, a Voice server of its own, for each.
type Platform struct {
	// Channels are the server's channels. Set it before the first Connect.
	Channels []voice.Channel
	// Refuse, if set, is asked before each Connect; an error it returns
	// fails that attempt.
	Refuse func(cfg voice.Config) error
	// Unreachable makes Connect wait until its context ends, as for a
	// server that never answers.
	Unreachable atomic.Bool
	// LockedChannels are the passwords of the channels that have one, by
	// channel ID. Set it before the first Connect.
	LockedChannels map[string]string
	// NoNewIdentity makes NewIdentity fail with voice.ErrNoNewIdentity, as
	// on a platform whose identities can't be generated.
	NoNewIdentity bool
	// Accounts are the bot accounts of a platform that has them, by token,
	// all at the address in their Account.Address. Set it before the first
	// CheckAccount.
	Accounts map[string]voice.Account
	// ChatDelay is how long saying something in the channel takes, as while a
	// platform's rate limit is waited out. Set it before the first Connect.
	ChatDelay time.Duration

	mu       sync.Mutex
	ids      int
	attempts []Attempt
	sessions []*Session
	// clients are the other clients on the server, by ID.
	clients []voice.Client
	// bitrates are the channels' bitrates set with SetBitrate, by channel ID.
	bitrates map[string]int
}

// SetBitrate changes the bitrate of the channel with that ID, as someone who
// edits it on the Voice server.
func (p *Platform) SetBitrate(channelID string, bitrate int) {
	p.mu.Lock()
	if p.bitrates == nil {
		p.bitrates = map[string]int{}
	}
	p.bitrates[channelID] = bitrate
	p.mu.Unlock()
	p.changed()
}

// Join puts c on the server, in its channel, as someone connecting.
func (p *Platform) Join(c voice.Client) {
	p.mu.Lock()
	p.clients = append(p.clients, c)
	p.mu.Unlock()
	p.changed()
}

// Leave takes the client with that ID off the server.
func (p *Platform) Leave(id string) {
	p.mu.Lock()
	p.clients = slices.DeleteFunc(p.clients, func(c voice.Client) bool { return c.ID == id })
	p.mu.Unlock()
	p.changed()
}

// MoveClient moves the client with that ID to the channel with channelID.
func (p *Platform) MoveClient(id, channelID string) {
	p.editClient(id, func(c *voice.Client) { c.ChannelID = channelID })
}

// Talk makes the client with that ID start or stop talking.
func (p *Platform) Talk(id string, talking bool) {
	p.editClient(id, func(c *voice.Client) { c.Talking = talking })
}

func (p *Platform) editClient(id string, edit func(*voice.Client)) {
	p.mu.Lock()
	for i := range p.clients {
		if p.clients[i].ID == id {
			edit(&p.clients[i])
		}
	}
	p.mu.Unlock()
	p.changed()
}

// changed tells every live Session that something changed.
func (p *Platform) changed() {
	for _, s := range p.Live() {
		s.changed()
	}
}

// Attempt is one call of Connect.
type Attempt struct {
	Config voice.Config
	At     time.Time
	Err    error
}

// NewIdentity returns a new identity, numbered, unless NoNewIdentity is set.
func (p *Platform) NewIdentity(context.Context) (voice.Identity, error) {
	if p.NoNewIdentity {
		return voice.Identity{}, voice.ErrNoNewIdentity
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ids++
	return voice.Identity{Secret: fmt.Sprintf("secret-%d", p.ids), Public: fmt.Sprintf("uid-%d", p.ids)}, nil
}

// CheckAccount returns the account in Accounts with that token, or what a
// platform says about a wrong address or token.
func (p *Platform) CheckAccount(_ context.Context, address, token string) (voice.Account, error) {
	account, ok := p.Accounts[token]
	at := func(a voice.Account) bool { return a.Address == voice.Fluxer.NormaliseAddress(address) }
	switch {
	case ok && at(account):
		return account, nil
	case slices.ContainsFunc(slices.Collect(maps.Values(p.Accounts)), at):
		return voice.Account{}, voice.ErrBadToken
	}
	return voice.Account{}, voice.ErrNoInstallation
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
	s := &Session{p: p, cfg: cfg, done: make(chan struct{}), messages: make(chan voice.Message, 16), changes: make(chan struct{}, 1),
		nickname: cfg.Nickname}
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
	changes     chan struct{}
	moves       []string
	replies     []Reply
	said        []string
	description string
	// descriptions counts how often the description was set.
	descriptions int
	nickname     string
	misnamed     string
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

func (s *Session) SendChannelMessage(ctx context.Context, text string) error {
	if s.p.ChatDelay > 0 {
		select {
		case <-time.After(s.p.ChatDelay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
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
	s.descriptions++
	return nil
}

// Description returns the Session's description.
func (s *Session) Description() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.description
}

// Descriptions returns how often the description was set or cleared.
func (s *Session) Descriptions() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.descriptions
}

// SetNickname gives the Session another nickname.
func (s *Session) SetNickname(nickname string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nickname = nickname
}

// Nickname returns the nickname the Session was given last.
func (s *Session) Nickname() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nickname
}

// Misname makes the Session go by another name than its nickname, for that
// reason, or no longer for "".
func (s *Session) Misname(reason string) {
	s.mu.Lock()
	s.misnamed = reason
	s.mu.Unlock()
	s.changed()
}

func (s *Session) NicknameProblem() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.misnamed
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
	ch := s.channel
	s.mu.Unlock()
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	if bitrate, ok := s.p.bitrates[ch.ID]; ok {
		ch.Bitrate = bitrate
	}
	return ch
}

func (s *Session) Channels() []voice.Channel {
	return append([]voice.Channel(nil), s.p.Channels...)
}

// Move moves the Session, unless the channel's password is in
// LockedChannels and password isn't it.
func (s *Session) Move(_ context.Context, channelID, password string) error {
	if err := s.moveTo(channelID, password, true); err != nil {
		return err
	}
	s.changed()
	return nil
}

// Drag moves the Session to the channel with that ID as someone else on
// the server would.
func (s *Session) Drag(channelID string) {
	if err := s.moveTo(channelID, "", false); err == nil {
		s.changed()
	}
}

func (s *Session) moveTo(channelID, password string, own bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return errors.New("voicetest: not connected")
	}
	if own {
		s.moves = append(s.moves, channelID)
	}
	if want, locked := s.p.LockedChannels[channelID]; own && locked && want != password {
		return fmt.Errorf("%w: wrong channel password", voice.ErrRefused)
	}
	for _, ch := range s.p.Channels {
		if ch.ID == channelID {
			s.channel = ch
			return nil
		}
	}
	return fmt.Errorf("voicetest: no channel %q", channelID)
}

// Silence makes nobody hear the Session in its channel, for that reason, or
// everybody again for "".
func (s *Session) Silence(reason string) {
	s.mu.Lock()
	s.channel.Silenced = reason
	s.mu.Unlock()
	s.changed()
}

// Moves returns the IDs of the channels the Session tried to move itself
// to, whether it got in or not.
func (s *Session) Moves() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.moves...)
}

// Clients returns the other clients on the server.
func (s *Session) Clients() []voice.Client {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	return append([]voice.Client(nil), s.p.clients...)
}

func (s *Session) Changes() <-chan struct{} { return s.changes }

func (s *Session) changed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	select {
	case s.changes <- struct{}{}:
	default:
	}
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
	close(s.changes)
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
