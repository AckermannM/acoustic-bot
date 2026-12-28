// Package ts3 is the TeamSpeak 3 adapter behind the voice seam. It is the
// only package that imports teamspeak-go (PRD 3.6), pinned to an exact
// version in go.mod: its API is still beta.
package ts3

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/honeybbq/teamspeak-go"
	"github.com/honeybbq/teamspeak-go/client"
	"github.com/honeybbq/teamspeak-go/errcode"
	"github.com/honeybbq/teamspeak-go/identity"
)

// IdentityLevel is the security level of a new identity: what TeamSpeak
// servers ask for by default, and quick to generate.
const IdentityLevel = 8

// goodbyeTimeout bounds how long a Session that ended on its own may take to
// close.
const goodbyeTimeout = 5 * time.Second

// Platform is TeamSpeak 3.
type Platform struct {
	// Log receives teamspeak-go's log; nil means slog.Default.
	Log *slog.Logger
}

var (
	_ voice.Platform          = Platform{}
	_ voice.IdentityGenerator = Platform{}
)

// NewIdentity generates a fresh TeamSpeak identity.
func (p Platform) NewIdentity(ctx context.Context) (voice.Identity, error) {
	id, err := identity.Generate(ctx, IdentityLevel)
	if err != nil {
		return voice.Identity{}, fmt.Errorf("generate TeamSpeak identity: %w", err)
	}
	return voice.Identity{
		Secret: id.Export(),
		Public: string(id.UID(identity.UIDAlgorithmForVersion("3"))),
	}, nil
}

// Connect connects to a TeamSpeak 3 server. teamspeak-go's own reconnect
// stays off: the Instance decides when to try again.
func (p Platform) Connect(ctx context.Context, cfg voice.Config) (voice.Session, error) {
	log := p.Log
	if log == nil {
		log = slog.Default()
	}
	id, err := identity.Parse(cfg.Identity)
	if err != nil {
		return nil, fmt.Errorf("%w: the stored identity is unreadable: %w", voice.ErrRefused, err)
	}
	opts := []client.Option{client.WithLogger(log.With("lib", "teamspeak-go"))}
	if cfg.ServerPassword != "" {
		opts = append(opts, client.WithServerPassword(cfg.ServerPassword))
	}
	// TeamSpeak's default channel is a path, or "/" and the channel ID.
	defaultChannel := cfg.Channel
	if cfg.ChannelID != "" {
		defaultChannel = "/" + cfg.ChannelID
	}
	if defaultChannel != "" {
		opts = append(opts, client.WithDefaultChannel(defaultChannel))
		if cfg.ChannelPassword != "" {
			opts = append(opts, client.WithDefaultChannelPassword(cfg.ChannelPassword))
		}
	}
	c, err := client.New(id, cfg.Address, cfg.Nickname, opts...)
	if err != nil {
		return nil, classify(err)
	}
	s := &session{c: c, done: make(chan struct{}), messages: make(chan voice.Message, messageBuffer),
		changes: make(chan struct{}, 1), log: log}
	c.OnDisconnected(func(e client.DisconnectedEvent) { s.end(e.Err) })
	c.OnTextMessage(s.heard)
	c.OnViewChanged(func(client.ViewChangedEvent) { s.changed() })
	voiceIn, err := c.NewVoiceReceiver(client.VoiceReceiverOptions{})
	if err != nil {
		return nil, err
	}
	listenCtx, stopListening := context.WithCancel(context.Background())
	s.stopListening = func() {
		stopListening()
		_ = voiceIn.Close()
	}
	if err := c.Connect(ctx); err != nil {
		// An attempt abandoned mid-handshake may already have a session
		// on the server; say goodbye so it doesn't linger as a ghost.
		s.disconnectAfterFailure()
		s.stopListening()
		return nil, classify(err)
	}
	// The channel is known only once the server has sent its view, not
	// when the connection is ready: ChannelID reads 0 until then.
	if err := c.WaitView(ctx); err != nil {
		s.disconnectAfterFailure()
		s.stopListening()
		return nil, classify(err)
	}
	// The view holds the clients of the channels it subscribes to: all of
	// them, so that Follow me sees its client wherever they go.
	if err := c.SubscribeAllChannels(ctx); err != nil {
		log.Warn("Instance couldn't subscribe to every channel; it sees only its own", "err", err)
	}
	go s.listen(listenCtx, voiceIn)
	if err := s.joinConfigured(ctx, cfg); err != nil {
		// Stay connected where the Voice server put us; the status
		// shows it.
		log.Warn("Instance couldn't join its channel", "channel", cfg.Channel, "channel_id", cfg.ChannelID, "err", err)
	}
	return s, nil
}

// messageBuffer is how many chat messages wait to be answered before more
// are dropped.
const messageBuffer = 32

type session struct {
	c        *client.Client
	done     chan struct{}
	messages chan voice.Message
	log      *slog.Logger

	// changes has a value after the view or who talks changed.
	changes chan struct{}
	// stopListening stops tracking who talks.
	stopListening func()

	mu    sync.Mutex
	err   error
	ended bool
	talk  talkers
}

func (s *session) Changes() <-chan struct{} { return s.changes }

// changed signals a change, unless one already waits or the session ended.
func (s *session) changed() {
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

// Clients returns the other voice clients the view holds, with who talks.
func (s *session) Clients() []voice.Client {
	own := s.c.ClientID()
	entries := s.c.View().Clients()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]voice.Client, 0, len(entries))
	for _, e := range entries {
		if e.ID == own || e.Type != teamspeak.ClientTypeVoice {
			continue
		}
		c := voice.Client{
			ID:        strconv.FormatUint(uint64(e.ID), 10),
			Nickname:  e.Nickname,
			ChannelID: strconv.FormatUint(uint64(e.ChannelID), 10),
			Talking:   s.talk.talking(e.ID),
		}
		if e.UID != nil {
			c.UID = string(*e.UID)
		}
		out = append(out, c)
	}
	return out
}

func (s *session) end(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	s.ended, s.err = true, classify(err)
	close(s.done)
	close(s.messages)
	close(s.changes)
	s.stopListening()
}

// heard passes on a private or channel message from someone else. It
// never blocks teamspeak-go's event delivery: when too many messages wait,
// it drops this one.
func (s *session) heard(e client.TextMessageEvent) {
	var private bool
	switch e.TargetMode {
	case teamspeak.TextMessageTargetClient:
		private = true
	case teamspeak.TextMessageTargetChannel:
	default:
		return
	}
	if e.InvokerID == s.c.ClientID() {
		return
	}
	groups := make([]int64, len(e.InvokerGroups))
	for i, g := range e.InvokerGroups {
		groups[i] = int64(g)
	}
	m := voice.Message{
		Text:    e.Message,
		Private: private,
		From: voice.Speaker{
			ID:           strconv.FormatUint(uint64(e.InvokerID), 10),
			UID:          string(e.InvokerUID),
			Nickname:     e.InvokerName,
			ServerGroups: groups,
		},
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	select {
	case s.messages <- m:
	default:
		s.log.Warn("too many chat messages waiting; dropped one")
	}
}

func (s *session) Messages() <-chan voice.Message { return s.messages }

func (s *session) Reply(ctx context.Context, m voice.Message, text string) error {
	if !m.Private {
		return classify(s.c.SendChannelMessage(ctx, text))
	}
	clid, err := strconv.ParseUint(m.From.ID, 10, 16)
	if err != nil {
		return fmt.Errorf("no client %q", m.From.ID)
	}
	return classify(s.c.SendPrivateMessage(ctx, teamspeak.ClientID(clid), text))
}

func (s *session) SendChannelMessage(ctx context.Context, text string) error {
	return classify(s.c.SendChannelMessage(ctx, text))
}

func (s *session) SetDescription(ctx context.Context, text string) error {
	return classify(s.c.EditClient(ctx, s.c.ClientID(), teamspeak.ClientEditOptions{Description: &text}))
}

func (s *session) Done() <-chan struct{} { return s.done }

func (s *session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *session) Disconnect(ctx context.Context) error {
	return s.c.Disconnect(ctx)
}

func (s *session) SendOpus(frame []byte) error {
	return s.c.SendVoice(frame, teamspeak.CodecOpusMusic, client.VoiceOptions{})
}

func (s *session) disconnectAfterFailure() {
	ctx, cancel := context.WithTimeout(context.Background(), goodbyeTimeout)
	defer cancel()
	_ = s.c.Disconnect(ctx)
}

func (s *session) Channel() voice.Channel {
	v := s.c.View()
	return channel(v, s.c.ChannelID())
}

func (s *session) Channels() []voice.Channel {
	v := s.c.View()
	chs := v.Channels()
	out := make([]voice.Channel, 0, len(chs))
	for _, ch := range chs {
		out = append(out, channel(v, ch.ID))
	}
	return out
}

func (s *session) Move(ctx context.Context, channelID, password string) error {
	cid, err := strconv.ParseUint(channelID, 10, 64)
	if err != nil {
		return fmt.Errorf("no channel %q", channelID)
	}
	if err := s.c.MoveClient(ctx, s.c.ClientID(), teamspeak.ChannelID(cid), teamspeak.ClientMoveOptions{Password: password}); err != nil {
		return classify(err)
	}
	return nil
}

// joinConfigured moves to the channel cfg names, by ID or by path, unless
// the Session is in it already.
func (s *session) joinConfigured(ctx context.Context, cfg voice.Config) error {
	here := s.Channel()
	switch {
	case cfg.ChannelID != "":
		if here.ID == cfg.ChannelID {
			return nil
		}
		return s.Move(ctx, cfg.ChannelID, cfg.ChannelPassword)
	case cfg.Channel != "":
		if here.Path == cfg.Channel {
			return nil
		}
		for _, ch := range s.Channels() {
			if ch.Path == cfg.Channel {
				return s.Move(ctx, ch.ID, cfg.ChannelPassword)
			}
		}
		return fmt.Errorf("the Voice server has no channel %q", cfg.Channel)
	}
	return nil
}

// channel describes the channel with that ID as the view has it.
func channel(v client.ServerView, id teamspeak.ChannelID) voice.Channel {
	path := v.Path(id)
	if len(path) == 0 {
		return voice.Channel{ID: strconv.FormatUint(uint64(id), 10)}
	}
	names := make([]string, len(path))
	for i, ch := range path {
		names[i] = ch.Name
	}
	ch := path[len(path)-1]
	out := voice.Channel{
		ID:   strconv.FormatUint(uint64(ch.ID), 10),
		Name: ch.Name,
		Path: strings.Join(names, "/"),
	}
	if ch.ParentID != 0 {
		out.ParentID = strconv.FormatUint(uint64(ch.ParentID), 10)
	}
	return out
}

// permanent maps the server errors that trying again won't fix.
var permanent = map[errcode.Code]error{
	errcode.ConnectFailedBanned:           voice.ErrBanned,
	errcode.BanFlooding:                   voice.ErrBanned,
	errcode.ServerInvalidPassword:         voice.ErrRefused,
	errcode.ChannelInvalidPassword:        voice.ErrRefused,
	errcode.PermissionsClientInsufficient: voice.ErrRefused,
}

// classify wraps err in the voice error that says whether it is worth
// another attempt. Errors it doesn't know, such as 521 for a session the
// server hasn't reaped yet, are left as they are: worth retrying.
func classify(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, client.ErrInvalidAddress) {
		return fmt.Errorf("%w: %w", voice.ErrRefused, err)
	}
	if removed, ok := errors.AsType[*client.RemovedError](err); ok {
		switch removed.Reason {
		case teamspeak.ReasonKickServerBan:
			return fmt.Errorf("%w: %w", voice.ErrBanned, err)
		case teamspeak.ReasonKickServer:
			return fmt.Errorf("%w: %w", voice.ErrKicked, err)
		}
	}
	if serverErr, ok := errors.AsType[*teamspeak.ServerError](err); ok {
		if kind, ok := permanent[serverErr.Code]; ok {
			return fmt.Errorf("%w: %w", kind, err)
		}
	}
	return err
}
