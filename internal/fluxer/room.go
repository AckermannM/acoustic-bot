package fluxer

import (
	"context"
	"errors"

	fluxervoice "github.com/invaliduser231/fluxer-go/voice"
	"github.com/livekit/protocol/logger"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

// Room is the room that carries a voice channel's audio. LiveKit's can't be
// faked, so the adapter reaches it only through this.
type Room interface {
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

// liveKitRoom is a Room on LiveKit's SDK.
type liveKitRoom struct {
	room *lksdk.Room
}

func (r liveKitRoom) Disconnect() { r.room.Disconnect() }

// joinLiveKit is the JoinRoom that uses LiveKit's SDK.
func joinLiveKit(ctx context.Context, endpoint, token string, events RoomEvents) (Room, error) {
	cb := lksdk.NewRoomCallback()
	cb.OnDisconnectedWithReason = func(reason lksdk.DisconnectionReason) { events.Lost(string(reason)) }
	room := lksdk.NewRoom(cb)
	err := room.JoinWithContextAndToken(ctx, endpoint, token,
		lksdk.WithAutoSubscribe(false), lksdk.WithLogger(logger.GetDiscardLogger()))
	if err != nil {
		return nil, err
	}
	return liveKitRoom{room: room}, nil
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
