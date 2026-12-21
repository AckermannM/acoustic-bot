package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

type playlistBody struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedBy *struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	} `json:"createdBy"`
	Length     int         `json:"length"`
	DurationMs int64       `json:"durationMs"`
	Tracks     []trackBody `json:"tracks"`
}

func playlistPath(id int64) string { return fmt.Sprintf("/api/v1/playlists/%d", id) }

// playlist has c create a Playlist with body, failing the test unless it
// is created.
func (c *client) playlist(body map[string]any) playlistBody {
	c.t.Helper()
	res := c.do(http.MethodPost, "/api/v1/playlists", mustJSON(body))
	if res.Code != http.StatusCreated {
		c.t.Fatalf("create Playlist %v: status = %d, body %s", body, res.Code, res.Body)
	}
	return decodeAs[playlistBody](c.t, res)
}

func (h *host) playlistTitles(id int64) string {
	h.t.Helper()
	res := h.owner.do(http.MethodGet, playlistPath(id), "")
	if res.Code != http.StatusOK {
		h.t.Fatalf("GET Playlist %d: status = %d, body %s", id, res.Code, res.Body)
	}
	var out []string
	for _, t := range decodeAs[playlistBody](h.t, res).Tracks {
		out = append(out, t.Title)
	}
	return strings.Join(out, ",")
}

// libraryTracks uploads a Track for each name, titled by it, and returns
// their IDs by name.
func (h *host) libraryTracks(names ...string) map[string]int64 {
	h.t.Helper()
	ids := map[string]int64{}
	for _, n := range names {
		_, tracks, _ := h.owner.upload(upload{n + ".mp3", "music " + n})
		ids[n] = tracks[0].ID
	}
	return ids
}

func TestPlaylistsAreCreatedEditedAndDeletedOwnOrAny(t *testing.T) {
	h := newHost(t)
	tr := h.libraryTracks("A", "B", "C")
	carol, carolUser := h.addUser("carol")
	h.grant(toUser(h.role("Curator"), carolUser))
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), bobUser))

	// A Playlist is ordered and may hold the same Track more than once.
	mine := carol.playlist(map[string]any{"name": " Evening ", "trackIds": []int64{tr["A"], tr["B"], tr["A"]}})
	if mine.Name != "Evening" || mine.Length != 3 || mine.CreatedBy == nil || mine.CreatedBy.Username != "carol" {
		t.Errorf("created %+v, want Evening by carol with 3 Tracks", mine)
	}
	if got := h.playlistTitles(mine.ID); got != "A,B,A" {
		t.Errorf("Tracks = %s, want A,B,A", got)
	}
	theirs := h.owner.playlist(map[string]any{"name": "Morning"})

	if res := bob.do(http.MethodPost, "/api/v1/playlists", `{"name":"Nope"}`); res.Code != http.StatusForbidden {
		t.Errorf("a Listener creates a Playlist: status = %d, want 403", res.Code)
	}
	if res := bob.do(http.MethodGet, "/api/v1/playlists", ""); res.Code != http.StatusOK || len(decodeAs[[]playlistBody](t, res)) != 2 {
		t.Errorf("a Listener lists Playlists: status = %d, want both", res.Code)
	}
	for _, bad := range []string{`{"name":"  "}`, `{"name":"X","trackIds":[999]}`} {
		if res := carol.do(http.MethodPost, "/api/v1/playlists", bad); res.Code != http.StatusBadRequest && res.Code != http.StatusNotFound {
			t.Errorf("create with %s: status = %d, want 400 or 404", bad, res.Code)
		}
	}

	edit := mustJSON(map[string]any{"name": "Late evening", "trackIds": []int64{tr["C"], tr["A"]}})
	if res := carol.do(http.MethodPatch, playlistPath(mine.ID), edit); res.Code != http.StatusOK {
		t.Fatalf("a Curator edits their own Playlist: status = %d, body %s", res.Code, res.Body)
	}
	if got := h.playlistTitles(mine.ID); got != "C,A" {
		t.Errorf("after editing: Tracks = %s, want C,A", got)
	}
	if res := carol.do(http.MethodPatch, playlistPath(theirs.ID), `{"name":"Mine now"}`); res.Code != http.StatusForbidden {
		t.Errorf("a Curator edits someone else's Playlist: status = %d, want 403", res.Code)
	}
	if res := h.owner.do(http.MethodPatch, playlistPath(mine.ID), `{"name":"Owned"}`); res.Code != http.StatusOK {
		t.Errorf("edit any: status = %d", res.Code)
	}
	if res := carol.do(http.MethodDelete, playlistPath(theirs.ID), ""); res.Code != http.StatusForbidden {
		t.Errorf("a Curator deletes someone else's Playlist: status = %d, want 403", res.Code)
	}
	if res := carol.do(http.MethodDelete, playlistPath(mine.ID), ""); res.Code != http.StatusNoContent {
		t.Errorf("a Curator deletes their own Playlist: status = %d", res.Code)
	}
	if res := h.owner.do(http.MethodGet, playlistPath(mine.ID), ""); res.Code != http.StatusNotFound {
		t.Errorf("GET a deleted Playlist: status = %d, want 404", res.Code)
	}
}

func TestFoldersAreAddedToAPlaylistInTreeOrder(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	indie := h.owner.folder("indie", rock.ID)
	alt := h.owner.folder("Alt", rock.ID)
	h.owner.uploadTo(rock.ID, upload{"Track 10.mp3", "r10"}, upload{"track 2.mp3", "r2"})
	h.owner.uploadTo(indie.ID, upload{"Indie.mp3", "i"})
	h.owner.uploadTo(alt.ID, upload{"Alt.mp3", "a"})
	_, top, _ := h.owner.upload(upload{"Top.mp3", "t"})

	p := h.owner.playlist(map[string]any{"name": "Rock", "trackIds": []int64{top[0].ID}})
	// Indie is inside Rock, so it comes once, with Rock.
	body := mustJSON(map[string]any{"folderIds": []int64{indie.ID, rock.ID}})
	if res := h.owner.do(http.MethodPost, playlistPath(p.ID)+"/tracks", body); res.Code != http.StatusOK {
		t.Fatalf("add folders: status = %d, body %s", res.Code, res.Body)
	}
	if got, want := h.playlistTitles(p.ID), "Top,Alt,Indie,track 2,Track 10"; got != want {
		t.Errorf("Tracks = %s, want %s", got, want)
	}
	if res := h.owner.do(http.MethodPost, playlistPath(p.ID)+"/tracks", `{"folderIds":[999]}`); res.Code != http.StatusNotFound {
		t.Errorf("add a missing folder: status = %d, want 404", res.Code)
	}
}

func TestTheWarningBeforeDeletingATrackListsItsPlaylists(t *testing.T) {
	h := newHost(t)
	tr := h.libraryTracks("A", "B")
	evening := h.owner.playlist(map[string]any{"name": "Evening", "trackIds": []int64{tr["A"], tr["B"], tr["A"]}})
	h.owner.playlist(map[string]any{"name": "Morning", "trackIds": []int64{tr["B"]}})
	h.owner.playlist(map[string]any{"name": "Party", "trackIds": []int64{tr["A"]}})

	res := h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/playlists?track=%d", tr["A"]), "")
	var names []string
	for _, p := range decodeAs[[]playlistBody](t, res) {
		names = append(names, p.Name)
	}
	if got := strings.Join(names, ","); got != "Evening,Party" {
		t.Errorf("Playlists with A = %s, want Evening,Party", got)
	}

	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/tracks/%d", tr["A"]), ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete A: status = %d", res.Code)
	}
	if got := h.playlistTitles(evening.ID); got != "B" {
		t.Errorf("after deleting A: Evening = %s, want B", got)
	}
}

type playbackBody struct {
	Repeat        string          `json:"repeat"`
	Shuffle       bool            `json:"shuffle"`
	IdleSource    *map[string]int `json:"idleSource"`
	StartupSource *map[string]int `json:"startupSource"`
	Status        struct {
		Playing *struct {
			Title string `json:"title"`
		} `json:"playing"`
		Playlist *struct {
			ID       int64  `json:"id"`
			Name     string `json:"name"`
			Position int    `json:"position"`
			Length   int    `json:"length"`
		} `json:"playlist"`
		Repeat  string `json:"repeat"`
		Shuffle bool   `json:"shuffle"`
	} `json:"status"`
}

func (h *host) playback(id int64) playbackBody {
	h.t.Helper()
	return decodeAs[playbackBody](h.t, h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/instances/%d", id), ""))
}

func TestAPlaylistPlaysOnAnInstanceWithRepeatAndShuffleKeptAcrossRestarts(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A", "B")
	p := h.owner.playlist(map[string]any{"name": "Evening", "trackIds": []int64{tr["B"], tr["A"]}})
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), bobUser))

	body := mustJSON(map[string]any{"playlistId": p.ID})
	if res := bob.do(http.MethodPost, base+"/playlist", body); res.Code != http.StatusForbidden {
		t.Errorf("a Listener starts a Playlist: status = %d, want 403", res.Code)
	}
	res := h.owner.do(http.MethodPost, base+"/playlist", body)
	if res.Code != http.StatusOK {
		t.Fatalf("start the Playlist: status = %d, body %s", res.Code, res.Body)
	}
	st := decodeAs[playbackBody](t, res).Status
	if st.Playing == nil || st.Playing.Title != "B" || st.Playlist == nil || st.Playlist.Name != "Evening" || st.Playlist.Length != 2 {
		t.Errorf("status = %+v, want B playing from Evening", st)
	}
	empty := h.owner.playlist(map[string]any{"name": "Empty"})
	if res := h.owner.do(http.MethodPost, base+"/playlist", mustJSON(map[string]any{"playlistId": empty.ID})); res.Code != http.StatusBadRequest {
		t.Errorf("start an empty Playlist: status = %d, want 400", res.Code)
	}
	if res := h.owner.do(http.MethodPost, base+"/playlist", `{"playlistId":999}`); res.Code != http.StatusNotFound {
		t.Errorf("start a missing Playlist: status = %d, want 404", res.Code)
	}

	if res := bob.do(http.MethodPut, base+"/repeat", `{"mode":"playlist"}`); res.Code != http.StatusForbidden {
		t.Errorf("a Listener sets repeat: status = %d, want 403", res.Code)
	}
	for _, bad := range []string{`{"mode":"always"}`, `{}`} {
		if res := h.owner.do(http.MethodPut, base+"/repeat", bad); res.Code != http.StatusBadRequest {
			t.Errorf("repeat %s: status = %d, want 400", bad, res.Code)
		}
	}
	if res := h.owner.do(http.MethodPut, base+"/repeat", `{"mode":"playlist"}`); res.Code != http.StatusOK {
		t.Fatalf("set repeat: status = %d, body %s", res.Code, res.Body)
	}
	res = h.owner.do(http.MethodPut, base+"/shuffle", `{"shuffle":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("set shuffle: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[playbackBody](t, res); got.Repeat != "playlist" || !got.Shuffle || got.Status.Repeat != "playlist" || !got.Status.Shuffle {
		t.Errorf("after setting: %+v, want repeat playlist and shuffle in the info and the status", got)
	}

	// A restarted Host keeps both.
	h2 := h.restarted()
	h2.owner.do(http.MethodPost, base+"/connect", "")
	h2.waitFor(id, "connected")
	if got := h2.playback(id); got.Repeat != "playlist" || !got.Shuffle || got.Status.Repeat != "playlist" || !got.Status.Shuffle {
		t.Errorf("after a restart: %+v, want repeat playlist and shuffle", got)
	}
}

func TestAPlaylistStartsAtTheTrackAskedFor(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A", "B", "C")
	p := h.owner.playlist(map[string]any{"name": "Evening", "trackIds": []int64{tr["A"], tr["B"], tr["C"], tr["B"]}})

	// A bad start is refused and the Instance is left alone.
	for _, bad := range []struct {
		start map[string]any
		code  int
	}{
		{map[string]any{"index": -1, "trackId": tr["A"]}, http.StatusBadRequest},
		{map[string]any{"index": 4, "trackId": tr["B"]}, http.StatusConflict},
		{map[string]any{"index": 1, "trackId": tr["C"]}, http.StatusConflict},
	} {
		res := h.owner.do(http.MethodPost, base+"/playlist", mustJSON(map[string]any{"playlistId": p.ID, "start": bad.start}))
		if res.Code != bad.code {
			t.Errorf("start %v: status = %d, want %d", bad.start, res.Code, bad.code)
		}
		if msg := decodeAs[map[string]any](t, res)["error"]; msg == "" || msg == nil {
			t.Errorf("start %v: no message", bad.start)
		}
		if st := h.playback(id).Status; st.Playing != nil || st.Playlist != nil {
			t.Errorf("after start %v: status = %+v, want nothing playing", bad.start, st)
		}
	}

	// The second B, at index 3.
	res := h.owner.do(http.MethodPost, base+"/playlist", mustJSON(map[string]any{"playlistId": p.ID, "start": map[string]any{"index": 3, "trackId": tr["B"]}}))
	if res.Code != http.StatusOK {
		t.Fatalf("start at 3: status = %d, body %s", res.Code, res.Body)
	}
	st := decodeAs[playbackBody](t, res).Status
	if st.Playing == nil || st.Playing.Title != "B" || st.Playlist == nil || st.Playlist.Position != 4 {
		t.Errorf("status = %+v, want B playing at 4 of Evening", st)
	}

	// Without a start, it plays from the first Track.
	res = h.owner.do(http.MethodPost, base+"/playlist", mustJSON(map[string]any{"playlistId": p.ID}))
	if st := decodeAs[playbackBody](t, res).Status; res.Code != http.StatusOK || st.Playing == nil || st.Playing.Title != "A" || st.Playlist.Position != 1 {
		t.Errorf("without a start: status %d, %+v; want A at 1", res.Code, st)
	}
}

func TestIdleAndStartupSourcesAreInstanceSettings(t *testing.T) {
	h := newHost(t)
	tr := h.libraryTracks("A", "B")
	p := h.owner.playlist(map[string]any{"name": "Morning", "trackIds": []int64{tr["B"], tr["A"]}})
	in := h.create(loungeJSON)
	path := fmt.Sprintf("/api/v1/instances/%d", in.ID)

	body := mustJSON(map[string]any{"idleSource": map[string]any{"trackId": tr["A"]}, "startupSource": map[string]any{"playlistId": p.ID}})
	if res := h.owner.do(http.MethodPatch, path, body); res.Code != http.StatusOK {
		t.Fatalf("set the sources: status = %d, body %s", res.Code, res.Body)
	}
	got := h.playback(in.ID)
	if got.IdleSource == nil || (*got.IdleSource)["trackId"] != int(tr["A"]) || got.StartupSource == nil || (*got.StartupSource)["playlistId"] != int(p.ID) {
		t.Errorf("sources = %v, %v; want Track A idle, Morning on startup", got.IdleSource, got.StartupSource)
	}
	for bad, want := range map[string]int{
		`{"idleSource":{"trackId":1,"playlistId":1}}`: http.StatusBadRequest,
		`{"idleSource":{}}`:                           http.StatusBadRequest,
		`{"idleSource":{"trackId":999}}`:              http.StatusNotFound,
		`{"startupSource":{"playlistId":999}}`:        http.StatusNotFound,
	} {
		if res := h.owner.do(http.MethodPatch, path, bad); res.Code != want {
			t.Errorf("PATCH %s: status = %d, want %d", bad, res.Code, want)
		}
	}

	// On connect the startup source plays.
	h.owner.do(http.MethodPost, path+"/connect", "")
	h.waitFor(in.ID, "connected")
	deadline := time.Now().Add(5 * time.Second)
	for st := h.playback(in.ID).Status; st.Playlist == nil || st.Playing == nil; st = h.playback(in.ID).Status {
		if time.Now().After(deadline) {
			t.Fatalf("after connecting: status = %+v, want Morning playing", st)
		}
		time.Sleep(time.Millisecond)
	}
	if st := h.playback(in.ID).Status; st.Playlist.Name != "Morning" || st.Playing.Title != "B" {
		t.Errorf("after connecting: %+v, want B from Morning", st)
	}

	// Deleting the Playlist leaves no startup source; null clears the idle one.
	h.owner.do(http.MethodDelete, playlistPath(p.ID), "")
	if res := h.owner.do(http.MethodPatch, path, `{"idleSource":null}`); res.Code != http.StatusOK {
		t.Fatalf("clear the idle source: status = %d", res.Code)
	}
	if got := h.playback(in.ID); got.IdleSource != nil || got.StartupSource != nil {
		t.Errorf("sources = %v, %v; want none", got.IdleSource, got.StartupSource)
	}
}

func TestWithoutAStartupSourceTheIdleSourcePlaysOnConnect(t *testing.T) {
	h := newHost(t)
	tr := h.libraryTracks("Idle")
	in := h.create(loungeJSON)
	path := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	if res := h.owner.do(http.MethodPatch, path, mustJSON(map[string]any{"idleSource": map[string]any{"trackId": tr["Idle"]}})); res.Code != http.StatusOK {
		t.Fatalf("set the idle source: status = %d, body %s", res.Code, res.Body)
	}
	h.owner.do(http.MethodPost, path+"/connect", "")
	h.waitFor(in.ID, "connected")
	deadline := time.Now().Add(5 * time.Second)
	for st := h.playback(in.ID).Status; st.Playing == nil || st.Playing.Title != "Idle"; st = h.playback(in.ID).Status {
		if time.Now().After(deadline) {
			t.Fatalf("after connecting: status = %+v, want the idle Track playing", st)
		}
		time.Sleep(time.Millisecond)
	}
}
