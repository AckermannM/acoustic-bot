package fluxer

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	fluxervoice "github.com/invaliduser231/fluxer-go/voice"
	"github.com/livekit/protocol/livekit"
	"github.com/livekit/protocol/logger"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// Room is the room that carries a voice channel's audio. LiveKit's can't be
// faked, so the adapter reaches it only through this.
type Room interface {
	// SendOpus sends one 20 ms frame of stereo Opus to the others in the
	// room; an empty one marks the end of the audio for now. An error means
	// that the room can't take it at the moment. While the bot may not speak
	// there, frames are taken and nobody hears them.
	SendOpus(frame []byte) error
	// Disconnect leaves the room.
	Disconnect()
}

// RoomEvents is what a Room reports. The functions may be called from any
// goroutine, and still are after a newer Room has replaced this one.
type RoomEvents struct {
	// Lost says that the room ended other than through Disconnect.
	Lost func(reason string)
}

// JoinRoom joins the room at endpoint with a token from the gateway.
type JoinRoom func(ctx context.Context, endpoint, token string, events RoomEvents) (Room, error)

// LiveKit's own logger prints the voice token when a join fails, so nothing
// it says reaches the log. This one is for what isn't tied to a room.
func init() { lksdk.SetLogger(logger.GetDiscardLogger()) }

const (
	// frameDuration is the length of an Opus frame.
	frameDuration = 20 * time.Millisecond
	// publishCheck is how often a room is checked for whether the music has
	// to be published, such as once the bot may speak.
	publishCheck = time.Second
	// endFrames is how many frames of silence end the audio, so that
	// listeners' decoders fade out rather than guess how it goes on.
	endFrames = 5
)

// silence is a frame of silent Opus.
var silence = []byte{0xF8, 0xFF, 0xFE}

// liveKitRoom is a Room on LiveKit's SDK.
type liveKitRoom struct {
	room  *lksdk.Room
	log   *slog.Logger
	left  chan struct{}
	leave sync.Once

	mu sync.Mutex
	// track is the music as published, nil until it is.
	track *lksdk.LocalTrack
}

func (r *liveKitRoom) Disconnect() {
	r.leave.Do(func() { close(r.left) })
	r.room.Disconnect()
}

func (r *liveKitRoom) SendOpus(frame []byte) error {
	r.mu.Lock()
	track := r.track
	r.mu.Unlock()
	switch {
	// The track itself would drop the frame without an error.
	case r.room.ConnectionState() != lksdk.ConnectionStateConnected:
		return errNoRoom
	case !r.maySpeak():
		return nil
	case track == nil || !track.IsBound():
		return errNoRoom
	case len(frame) > 0:
		return track.WriteSample(media.Sample{Data: frame, Duration: frameDuration}, nil)
	}
	for range endFrames {
		if err := track.WriteSample(media.Sample{Data: silence, Duration: frameDuration}, nil); err != nil {
			return err
		}
	}
	return nil
}

// maySpeak reports whether the room lets the bot publish music.
func (r *liveKitRoom) maySpeak() bool {
	p := r.room.LocalParticipant.Permissions()
	return p == nil || p.CanPublish &&
		(len(p.CanPublishSources) == 0 || slices.Contains(p.CanPublishSources, livekit.TrackSource_MICROPHONE))
}

// keepPublished publishes the music, and does so again when the bot may speak
// after it couldn't, until the room is left or lost.
func (r *liveKitRoom) keepPublished() {
	for {
		switch r.room.ConnectionState() {
		case lksdk.ConnectionStateDisconnected:
			return
		case lksdk.ConnectionStateConnected:
			if !r.maySpeak() {
				break
			}
			// A room that is left while it publishes fails that, too.
			if err := r.publish(); err != nil && r.room.ConnectionState() != lksdk.ConnectionStateDisconnected {
				r.log.Warn("couldn't publish the music on Fluxer; trying again", "err", err)
			}
		}
		select {
		case <-r.left:
			return
		case <-time.After(publishCheck):
		}
	}
}

// publish publishes the music in stereo, unless it is.
func (r *liveKitRoom) publish() error {
	if pub, ok := r.room.LocalParticipant.GetTrackPublication(livekit.TrackSource_MICROPHONE).(*lksdk.LocalTrackPublication); ok && pub != nil {
		// Fluxer mutes the track when it takes the permission to speak away,
		// but doesn't unmute it when it gives it back.
		pub.SetMuted(false)
		return nil
	}
	track, err := lksdk.NewLocalSampleTrack(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2})
	if err != nil {
		return err
	}
	_, err = r.room.LocalParticipant.PublishTrack(track, &lksdk.TrackPublicationOptions{
		Name: "music", Source: livekit.TrackSource_MICROPHONE, Stereo: true,
	})
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.track = track
	return nil
}

// joinLiveKit returns the JoinRoom that uses LiveKit's SDK.
func joinLiveKit(log *slog.Logger) JoinRoom {
	return func(ctx context.Context, endpoint, token string, events RoomEvents) (Room, error) {
		cb := lksdk.NewRoomCallback()
		cb.OnDisconnectedWithReason = func(reason lksdk.DisconnectionReason) { events.Lost(string(reason)) }
		r := &liveKitRoom{room: lksdk.NewRoom(cb), log: log, left: make(chan struct{})}
		err := r.room.JoinWithContextAndToken(ctx, endpoint, token,
			lksdk.WithAutoSubscribe(false), lksdk.WithLogger(logger.GetDiscardLogger()))
		if err != nil {
			return nil, err
		}
		go r.keepPublished()
		return r, nil
	}
}

// moduleRoom is a Room as fluxer-go's voice module wants it.
type moduleRoom struct{ Room }

// Publish is never used: the adapter publishes on its own Room.
func (moduleRoom) Publish(*lksdk.LocalTrack, lksdk.TrackPublicationOptions) (func() error, error) {
	return nil, errors.ErrUnsupported
}

// connector lets fluxer-go's voice module join rooms with join.
func connector(join JoinRoom) fluxervoice.Connector {
	return func(ctx context.Context, endpoint, token string, cb *lksdk.RoomCallback, _ bool) (fluxervoice.Room, error) {
		if endpoint == "" {
			return nil, errors.New("the Voice server gave no address for the voice channel")
		}
		room, err := join(ctx, endpoint, token, RoomEvents{
			Lost: func(reason string) { cb.OnDisconnectedWithReason(lksdk.DisconnectionReason(reason)) },
		})
		if err != nil {
			return nil, err
		}
		return moduleRoom{room}, nil
	}
}
