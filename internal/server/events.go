package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// eventWriteTimeout bounds sending one event, so a client that stopped
// reading is let go.
const eventWriteTimeout = 10 * time.Second

// event is one message on the /api/v1/events WebSocket:
//
//   - "instances": every Instance, sent first; for a Companion App, those
//     it hears of (see events);
//   - "instance": one Instance that changed, or is new: its connection,
//     what it plays (the Sound included), its Queue, volume or settings,
//     or whether the User is in its channel (youAreHere), which changes
//     as they join or leave it and as they link or unlink a Voice
//     identity;
//   - "instanceRemoved": the Instance with that ID was deleted;
//   - "library": the contents of these folders changed, null for the top
//     of the Library; sent only to Users who may view the Library. It
//     carries no Library data: clients showing one of them fetch it again.
//   - "sounds": a Sound was added, edited or deleted; sent only to Users
//     who may list Sounds, while the soundboard is on. It carries no
//     Sounds: clients showing them fetch GET /api/v1/sounds again.
//   - "linkJob": a Link job the User started, from the web or from chat,
//     entered a phase (job); sent only to that User, never to a Companion
//     App. Every phase of every job is sent, in order, the last being
//     done, failed or cancelled.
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
	Job       *linkJobInfo   `json:"job,omitempty"`
}

// eventsNeed admits a session, or a Companion App that may hear of
// something: now-playing (playback:read) or the Sounds (sounds:read).
var eventsNeed = signedIn.withScope(access.ScopePlaybackRead, access.ScopeSoundsRead)

// Close codes of the events WebSocket for a Companion App, after the HTTP
// statuses a request would get: its token is unknown or was revoked
// (authorise it again), or Companion Apps were turned off (keep the token
// for when they are back on).
const (
	closeAppRevoked = websocket.StatusCode(4401)
	closeAppsOff    = websocket.StatusCode(4409)
)

// events streams live events over a WebSocket, so that clients see
// now-playing, Queue and Library changes without polling. The session and the
// User's Permissions are checked again for every event; when the session
// ends, so does the stream. A Companion App hears of the Instances its
// grant covers if it holds playback:read, of the Sounds if it holds
// sounds:read, and never of the Library; revoking it, or turning
// Companion Apps off, closes its stream at once.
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
	changes := a.o.Store.WatchChanges()
	defer changes.Close()
	accessChanged, stop := a.accessChanged.listen()
	defer stop()
	byApp := c.app != nil
	// A Companion App hears of no Link jobs: it can't start one.
	var jobs *linkjobs.Watcher
	if !byApp {
		jobs = a.o.Jobs.Watch(c.user.ID)
		defer jobs.Close()
	}

	all, err := a.o.Store.Instances(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "events: list Instances", "err", err)
		_ = conn.Close(websocket.StatusInternalError, "")
		return
	}
	// shown are the Instances c was told of, so that it hears when one
	// it knows goes, even once its grant no longer covers it.
	shown := map[int64]bool{}
	snapshot := event{Type: "instances", Instances: make([]instanceInfo, 0, len(all))}
	for _, in := range all {
		if c.hearsOfInstance(in.ID) {
			snapshot.Instances = append(snapshot.Instances, a.instanceInfo(in, c))
			shown[in.ID] = true
		}
	}
	if send(ctx, conn, snapshot) != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-watch.C():
		case <-changes.C():
		case <-accessChanged:
		case <-jobs.C():
		}
		c, ok := a.eventsCaller(ctx, conn, r, byApp)
		if !ok {
			return
		}
		// A Link job's phases go before Instance changes, so that the
		// Instance playing what a job fetched never overtakes its end.
		for _, s := range jobs.States() {
			info := a.newLinkJobInfo(s)
			if send(ctx, conn, event{Type: "linkJob", Job: &info}) != nil {
				return
			}
		}
		// Library changes go first, whichever woke the loop, so an Instance
		// change heard after one never overtakes it.
		if folders := changes.FoldersChanged(); len(folders) > 0 && c.app == nil && c.perms.Has(access.LibraryView) {
			if send(ctx, conn, libraryEvent(folders)) != nil {
				return
			}
		}
		if changes.SoundsChanged() {
			hear, err := a.mayHearOfSounds(ctx, c)
			if err != nil {
				slog.ErrorContext(ctx, "events: may list Sounds", "err", err)
			}
			if hear && send(ctx, conn, event{Type: "sounds"}) != nil {
				return
			}
		}
		for _, id := range changedInstances(watch, changes, c, shown) {
			if !shown[id] && !c.hearsOfInstance(id) {
				continue
			}
			e, err := a.instanceEvent(ctx, id, c)
			if err != nil {
				slog.ErrorContext(ctx, "events: look up Instance", "instance", id, "err", err)
				continue
			}
			shown[id] = e.Type == "instance"
			if send(ctx, conn, e) != nil {
				return
			}
		}
	}
}

// changedInstances returns the Instances to tell c of again: those that
// changed, and when c's User linked or unlinked a Voice identity, every
// one c was told of, since whether they are in its channel may have
// changed (youAreHere).
func changedInstances(watch *instance.Watcher, changes *store.ChangeWatcher, c *caller, shown map[int64]bool) []int64 {
	ids := watch.Changed()
	if !slices.Contains(changes.VoiceIdentitiesChanged(), c.user.ID) {
		return ids
	}
	for id := range shown {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// eventsCaller looks up who makes r again, for the events WebSocket conn.
// When they may no longer hear events it closes conn, saying why, and
// returns false.
func (a *api) eventsCaller(ctx context.Context, conn *websocket.Conn, r *http.Request, byApp bool) (*caller, bool) {
	if byApp {
		on, err := a.features.On(ctx, feature.CompanionApps)
		if err != nil {
			slog.ErrorContext(ctx, "events: read Feature switch", "err", err)
			_ = conn.Close(websocket.StatusInternalError, "")
			return nil, false
		}
		if !on {
			_ = conn.Close(closeAppsOff, a.features.Reason(feature.CompanionApps))
			return nil, false
		}
	}
	c, missing, err := a.whoIs(r)
	switch missing {
	case appRevoked:
		_ = conn.Close(closeAppRevoked, appUnknown)
		return nil, false
	case signedOut:
		_ = conn.Close(websocket.StatusPolicyViolation, "signed out")
		return nil, false
	case lookupFailed:
		slog.ErrorContext(ctx, "events: look up session", "err", err)
		_ = conn.Close(websocket.StatusInternalError, "")
		return nil, false
	}
	return c, true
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
