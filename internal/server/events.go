package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// eventWriteTimeout bounds sending one event, so a client that stopped
// reading is let go.
const eventWriteTimeout = 10 * time.Second

// event is one message on the /api/v1/events WebSocket:
//
//   - "instances": every Instance, sent first;
//   - "instance": one Instance that changed, or is new: its connection,
//     what it plays (the Sound included), its Queue, volume or settings;
//   - "instanceRemoved": the Instance with that ID was deleted;
//   - "library": the contents of these folders changed, null for the top
//     of the Library; sent only to Users who may view the Library. It
//     carries no Library data: clients showing one of them fetch it again.
//   - "sounds": a Sound was added, edited or deleted; sent only to Users
//     who may list Sounds, while the soundboard is on. It carries no
//     Sounds: clients showing them fetch GET /api/v1/sounds again.
//
// Instances are shown as GET /api/v1/instances/{id} shows them, with what
// the User may do on each. instances is omitzero, not omitempty, so that
// the first event lists no Instances as [], not as nothing.
type event struct {
	Type      string         `json:"type"`
	Instances []instanceInfo `json:"instances,omitzero"`
	Instance  *instanceInfo  `json:"instance,omitempty"`
	ID        int64          `json:"id,omitempty"`
	Folders   []*int64       `json:"folders,omitempty"`
}

// events streams live events over a WebSocket, so that clients see
// now-playing, Queue and Library changes without polling. The session and the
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
	library := a.o.Store.WatchLibrary()
	defer library.Close()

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
		case <-library.C():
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
		// Library changes go first, whichever woke the loop, so an Instance
		// change heard after one never overtakes it.
		if folders := library.Changed(); len(folders) > 0 && c.perms.Has(access.LibraryView) {
			if send(ctx, conn, libraryEvent(folders)) != nil {
				return
			}
		}
		if library.SoundsChanged() {
			hear, err := a.mayHearOfSounds(ctx, c)
			if err != nil {
				slog.ErrorContext(ctx, "events: may list Sounds", "err", err)
			}
			if hear && send(ctx, conn, event{Type: "sounds"}) != nil {
				return
			}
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

// libraryEvent names the folders, 0 for the top of the Library, whose
// contents changed.
func libraryEvent(folders []int64) event {
	e := event{Type: "library", Folders: make([]*int64, 0, len(folders))}
	for _, f := range folders {
		e.Folders = append(e.Folders, idOrNull(f))
	}
	return e
}

func send(ctx context.Context, conn *websocket.Conn, e event) error {
	ctx, cancel := context.WithTimeout(ctx, eventWriteTimeout)
	defer cancel()
	return wsjson.Write(ctx, conn, e)
}
