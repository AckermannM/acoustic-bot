package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

// eventWriteTimeout bounds sending one event, so a client that stopped
// reading is let go.
const eventWriteTimeout = 10 * time.Second

// event is one message on the /api/v1/events WebSocket:
//
//   - "instances": every Instance, sent first;
//   - "instance": one Instance that changed, or is new: its connection,
//     what it plays, its Queue, volume or settings;
//   - "instanceRemoved": the Instance with that ID was deleted.
//
// Instances are shown as GET /api/v1/instances/{id} shows them, with what
// the User may do on each.
type event struct {
	Type      string         `json:"type"`
	Instances []instanceInfo `json:"instances,omitempty"`
	Instance  *instanceInfo  `json:"instance,omitempty"`
	ID        int64          `json:"id,omitempty"`
}

// events streams live events over a WebSocket, so that clients see
// now-playing and Queue changes without polling. The session and the
// User's Permissions are checked again for every event; when the session
// ends, so does the stream.
func (a *api) events(w http.ResponseWriter, r *http.Request, c *caller) {
	// Accept refuses browsers on other origins.
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	// Clients send nothing; reading answers pings and notices a close.
	ctx := conn.CloseRead(r.Context())
	watch := a.o.Instances.Watch()
	defer watch.Close()

	all, err := a.o.Store.Instances(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "events: list Instances", "err", err)
		_ = conn.Close(websocket.StatusInternalError, "")
		return
	}
	snapshot := event{Type: "instances", Instances: make([]instanceInfo, 0, len(all))}
	for _, in := range all {
		snapshot.Instances = append(snapshot.Instances, a.instanceInfo(in, c))
	}
	if send(ctx, conn, snapshot) != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-watch.C():
		}
		c, err := a.caller(r)
		if errors.Is(err, store.ErrNotFound) {
			_ = conn.Close(websocket.StatusPolicyViolation, "signed out")
			return
		}
		if err != nil {
			slog.ErrorContext(ctx, "events: look up session", "err", err)
			_ = conn.Close(websocket.StatusInternalError, "")
			return
		}
		for _, id := range watch.Changed() {
			e, err := a.instanceEvent(ctx, id, c)
			if err != nil {
				slog.ErrorContext(ctx, "events: look up Instance", "instance", id, "err", err)
				continue
			}
			if send(ctx, conn, e) != nil {
				return
			}
		}
	}
}

func (a *api) instanceEvent(ctx context.Context, id int64, c *caller) (event, error) {
	in, err := a.o.Store.Instance(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return event{Type: "instanceRemoved", ID: id}, nil
	}
	if err != nil {
		return event{}, err
	}
	info := a.instanceInfo(in, c)
	return event{Type: "instance", Instance: &info}, nil
}

func send(ctx context.Context, conn *websocket.Conn, e event) error {
	ctx, cancel := context.WithTimeout(ctx, eventWriteTimeout)
	defer cancel()
	return wsjson.Write(ctx, conn, e)
}
