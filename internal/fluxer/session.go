package fluxer

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/invaliduser231/fluxer-go"
)

// session is a voice.Session on Fluxer.
type session struct {
	log     *slog.Logger
	client  *fluxer.Client
	gateway *fluxer.Session
	// events hands out what the gateway sends. Its handlers run on the
	// goroutine that reads the gateway: they must not block, nor call the
	// API or join voice, whose answers arrive there too.
	events    *fluxer.Router
	community *community
	place     *place
	presence  *presence

	// stopGateway ends the gateway connection, gatewayDone is closed when it
	// has ended.
	stopGateway context.CancelFunc
	gatewayDone chan struct{}

	chat     chat
	status   *customStatus
	nickname *nickname
	closing  sync.Once
	done     chan struct{}
	changes  chan struct{}

	mu sync.Mutex
	// over is set, and done, changes and the chat's messages closed, when
	// the Session has ended.
	over bool
	err  error
}

var _ voice.Session = (*session)(nil)

func newSession(in *fluxer.Instance, client *fluxer.Client, cfg voice.Config, log *slog.Logger, join JoinRoom) *session {
	community := newCommunity(cfg.Community)
	s := &session{
		log:         log,
		client:      client,
		gateway:     in.NewSession(cfg.Identity),
		events:      fluxer.NewRouter(),
		community:   community,
		presence:    newPresence(community),
		gatewayDone: make(chan struct{}),
		done:        make(chan struct{}),
		chat:        newChat(),
		changes:     make(chan struct{}, 1),
	}
	s.events.OnError = func(event string, err error) {
		log.Error("couldn't handle an event from Fluxer", "event", event, "err", err)
	}
	s.nickname = newNickname(client, s.community, s.changed, log)
	s.nickname.set(cfg.Nickname)
	// First, as the others ask it who the bot account is.
	s.community.listen(s.events, func() {
		s.nickname.recheck()
		s.changed()
	}, s.lost)
	s.presence.listen(s.events, s.changed, s.lookUp)
	s.place = newPlace(cfg.Community, s.gateway, join, s.community.barred, s.events, s.changed, s.lost)
	s.listenToChat(s.events)
	s.status = newCustomStatus(s.gateway, log)
	s.status.listen(s.events)
	s.gateway.Logger = log.With("lib", "fluxer-go")
	s.gateway.IgnoredEvents = []string{"TYPING_START", "MESSAGE_REACTION_ADD", "MESSAGE_REACTION_REMOVE"}
	s.gateway.Handler = func(event string, data json.RawMessage) {
		s.events.Handle(event, data)
		s.place.pass(event, data)
	}
	return s
}

// start connects to the gateway and joins the voice channel. After an error,
// the caller closes the Session.
func (s *session) start(ctx context.Context, channelID string) error {
	gatewayCtx, stop := context.WithCancel(context.Background())
	s.stopGateway = stop
	go s.readDirectMessages()
	go s.status.run(s.done)
	go func() {
		err := s.gateway.Run(gatewayCtx)
		close(s.gatewayDone)
		if gatewayCtx.Err() == nil {
			s.close(classifyGateway(err))
		}
	}()
	select {
	case <-s.community.loaded:
	case <-s.done:
		return s.Err()
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	go s.nickname.run(s.done)
	if err := s.joinable(channelID); err != nil {
		return err
	}
	err := s.place.join(ctx, channelID)
	if errors.Is(err, errLeaving) || err == nil && s.ended() {
		// The Session ended meanwhile, which says more.
		<-s.done
		return s.Err()
	}
	return err
}

// lost ends the Session because of err, without waiting for it.
func (s *session) lost(err error) { go s.close(err) }

// close ends the Session: the bot leaves voice, then the gateway. It returns
// once that is done, whoever began it; the first err is the Session's.
func (s *session) close(err error) {
	s.closing.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			// Without a gateway there is nobody to say goodbye to.
			select {
			case <-s.gatewayDone:
				cancel()
			case <-ctx.Done():
			}
		}()
		if leaveErr := s.place.leave(ctx); leaveErr != nil {
			s.log.Warn("couldn't leave the voice channel cleanly", "err", leaveErr)
		}
		s.status.clear()
		s.stopGateway()
		<-s.gatewayDone

		s.mu.Lock()
		defer s.mu.Unlock()
		s.over, s.err = true, err
		close(s.done)
		close(s.chat.messages)
		close(s.changes)
	})
}

// ended reports whether the Session has ended.
func (s *session) ended() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.over
}

func (s *session) Done() <-chan struct{} { return s.done }

func (s *session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *session) Disconnect(context.Context) error {
	s.close(nil)
	return nil
}

func (s *session) Channel() voice.Channel {
	id := s.place.channel()
	ch, ok := s.community.voiceChannel(id)
	if !ok {
		ch = voice.Channel{ID: id, Bitrate: defaultBitrate}
	}
	ch.Silenced = cmp.Or(s.place.silence(), ch.Silenced)
	return ch
}

func (s *session) Channels() []voice.Channel { return s.community.voiceChannels() }

// joinable returns why the bot can't join the channel, as far as the community
// tells. Asking Fluxer would leave some answers out, such as that a channel
// doesn't exist, and peer-to-peer channels let bots in while they are empty.
func (s *session) joinable(channelID string) error {
	ch, ok := s.community.voiceChannel(channelID)
	switch {
	case !ok:
		return errNoSuchChannel
	case ch.Unavailable != "":
		return refusedFor(ch.Unavailable)
	}
	return nil
}

// Move moves the bot to another voice channel. Fluxer's channels have no
// passwords.
func (s *session) Move(ctx context.Context, channelID, _ string) error {
	if err := s.joinable(channelID); err != nil {
		return err
	}
	if err := s.place.move(ctx, channelID); err != nil {
		return err
	}
	s.changed()
	return nil
}
