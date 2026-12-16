package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// libraryEvent is an event on /api/v1/events as a Library view reads it.
type libraryEvent struct {
	Type    string   `json:"type"`
	Folders []*int64 `json:"folders"`
}

// eventStream is one client's /api/v1/events WebSocket.
type eventStream struct {
	t    *testing.T
	conn *websocket.Conn
	ctx  context.Context
}

// events opens the events WebSocket as c and reads past the first
// snapshot of every Instance.
func (h *host) events(c *client) *eventStream {
	h.t.Helper()
	s := h.openEvents(c)
	if e := s.next(); e.Type != "instances" {
		h.t.Fatalf("first event = %+v, want every Instance", e)
	}
	return s
}

// openEvents opens the events WebSocket as c, with its session cookie or,
// for a Companion App, its token.
func (h *host) openEvents(c *client) *eventStream {
	h.t.Helper()
	conn, status := h.dialEvents(c)
	if conn == nil {
		h.t.Fatalf("open the events WebSocket: status = %d", status)
	}
	ctx, cancel := context.WithTimeout(h.t.Context(), 5*time.Second)
	h.t.Cleanup(cancel)
	return &eventStream{t: h.t, conn: conn, ctx: ctx}
}

// dialEvents dials the events WebSocket as c and returns the connection,
// or nil and the status of the refusal.
func (h *host) dialEvents(c *client) (*websocket.Conn, int) {
	h.t.Helper()
	srv := httptest.NewServer(h.h)
	h.t.Cleanup(srv.Close)
	header := http.Header{}
	if c.cookie != nil {
		header.Set("Cookie", c.cookie.String())
	}
	if c.bearer != "" {
		header.Set("Authorization", "Bearer "+c.bearer)
	}
	conn, res, err := websocket.Dial(h.t.Context(), srv.URL+"/api/v1/events", &websocket.DialOptions{HTTPHeader: header})
	if res != nil && res.Body != nil {
		res.Body.Close()
	}
	if err != nil {
		if res == nil {
			h.t.Fatal(err)
		}
		return nil, res.StatusCode
	}
	h.t.Cleanup(func() { _ = conn.CloseNow() })
	return conn, res.StatusCode
}

// next reads the next event of any type.
func (s *eventStream) next() libraryEvent {
	s.t.Helper()
	_, data, err := s.conn.Read(s.ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	var e libraryEvent
	if err := json.Unmarshal(data, &e); err != nil {
		s.t.Fatal(err)
	}
	return e
}

// until reads events, each decoded as T, up to the first that want
// accepts, and returns it; what names the wait when none comes. The
// events loop tells in one pass of every change since the last one, as
// things stand when it sends: changes made in a row may come as one
// event, and one change may be told twice. So a test that changes
// something waits for the stream to show the state it expects, rather
// than reading a set number of events.
func until[T any](s *eventStream, what string, want func(T) bool) T {
	s.t.Helper()
	for {
		_, data, err := s.conn.Read(s.ctx)
		if err != nil {
			s.t.Fatalf("%s: %v", what, err)
		}
		var e T
		if err := json.Unmarshal(data, &e); err != nil {
			s.t.Fatal(err)
		}
		if want(e) {
			return e
		}
	}
}

// library reads up to the next library event and returns the folders it
// names, 0 for the top of the Library, in order.
func (s *eventStream) library() []int64 {
	s.t.Helper()
	for {
		e := s.next()
		if e.Type != "library" {
			continue
		}
		out := make([]int64, 0, len(e.Folders))
		for _, f := range e.Folders {
			if f == nil {
				out = append(out, 0)
			} else {
				out = append(out, *f)
			}
		}
		slices.Sort(out)
		return out
	}
}

// expectLibrary reads the next library event and checks it names exactly
// the folders want.
func (s *eventStream) expectLibrary(what string, want ...int64) {
	s.t.Helper()
	slices.Sort(want)
	if got := s.library(); !slices.Equal(got, want) {
		s.t.Errorf("%s: library event names %v, want %v (0 is the top)", what, got, want)
	}
}

func TestEveryLibraryChangeNamesTheFoldersItChanged(t *testing.T) {
	h := newHost(t)
	ev := h.events(h.owner)

	rock := h.owner.folder("Rock", 0)
	ev.expectLibrary("create a folder at the top", 0)
	jazz := h.owner.folder("Jazz", 0)
	ev.expectLibrary("create another", 0)
	indie := h.owner.folder("Indie", rock.ID)
	ev.expectLibrary("create a subfolder", rock.ID)

	_, up, _ := h.owner.uploadTo(rock.ID, upload{"a.mp3", "a"})
	ev.expectLibrary("upload into a folder", rock.ID)
	track := fmt.Sprintf("/api/v1/tracks/%d", up[0].ID)
	h.mustDo(http.MethodPatch, track, `{"title":"Renamed"}`)
	ev.expectLibrary("edit a Track", rock.ID)
	h.mustDo(http.MethodPatch, track, mustJSON(map[string]any{"folderId": jazz.ID}))
	ev.expectLibrary("move a Track", rock.ID, jazz.ID)
	h.mustDo(http.MethodPatch, track, `{"folderId":null}`)
	ev.expectLibrary("move a Track to the top", jazz.ID, 0)
	h.mustDo(http.MethodDelete, track, "")
	ev.expectLibrary("delete a Track", 0)

	folder := fmt.Sprintf("/api/v1/folders/%d", indie.ID)
	h.mustDo(http.MethodPatch, folder, `{"name":"Indie rock"}`)
	ev.expectLibrary("rename a folder", rock.ID, indie.ID)
	h.mustDo(http.MethodPatch, folder, mustJSON(map[string]any{"parentId": jazz.ID}))
	ev.expectLibrary("move a folder", rock.ID, jazz.ID, indie.ID)
	h.mustDo(http.MethodDelete, folder, "")
	ev.expectLibrary("delete a folder", jazz.ID, indie.ID)

	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/folders/%d", rock.ID+100), ""); res.Code != http.StatusNotFound {
		t.Fatalf("delete a missing folder: status = %d, want 404", res.Code)
	}
	h.owner.folder("Blues", 0)
	ev.expectLibrary("a failed change names nothing; the next one", 0)
}

func TestBulkMovesAndDeletesNameEveryFolderTheyChanged(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	indie := h.owner.folder("Indie", rock.ID)
	jazz := h.owner.folder("Jazz", 0)
	h.owner.uploadTo(indie.ID, upload{"a.mp3", "a"})
	_, inJazz, _ := h.owner.uploadTo(jazz.ID, upload{"b.mp3", "b"})
	ev := h.events(h.owner)

	h.mustDo(http.MethodPost, "/api/v1/library/move", items([]int64{indie.ID}, []int64{inJazz[0].ID}, map[string]any{"target": nil}))
	ev.expectLibrary("move a folder and a Track to the top", 0, rock.ID, jazz.ID, indie.ID)

	res := h.owner.do(http.MethodPost, "/api/v1/library/delete", dryRun([]int64{indie.ID}, nil))
	if res.Code != http.StatusOK {
		t.Fatalf("dry run: status = %d, body %s", res.Code, res.Body)
	}
	h.mustDo(http.MethodPost, "/api/v1/library/delete", items([]int64{indie.ID}, []int64{inJazz[0].ID}, nil))
	ev.expectLibrary("delete a folder with a Track and a Track (the dry run named nothing)", 0, indie.ID)
}

func TestOnlyUsersWhoMayViewTheLibraryHearOfItsChanges(t *testing.T) {
	h := newHost(t)
	stranger, _ := h.addUser("sam")
	listener, lu := h.addUser("lee")
	h.grant(toUser(h.role("Listener"), lu))
	strangerEvents := h.events(stranger)
	listenerEvents := h.events(listener)
	ownerEvents := h.events(h.owner)

	h.owner.folder("Rock", 0)
	ownerEvents.expectLibrary("the Owner", 0)
	listenerEvents.expectLibrary("a Listener", 0)
	// An Instance change after it is the next thing the stranger hears,
	// since the Library change before it was kept from them.
	h.create(loungeJSON)
	if e := strangerEvents.next(); e.Type != "instance" {
		t.Errorf("a User without view Library hears %+v, want only the Instance change after it", e)
	}
}
