package server_test

import (
	"fmt"
	"net/http"
	"testing"
)

type stationBody struct {
	ID       int64        `json:"id"`
	Name     string       `json:"name"`
	URL      string       `json:"url"`
	FolderID *int64       `json:"folderId"`
	AddedBy  *userRefBody `json:"addedBy"`
}

const radioURL = "https://radio.example.org/live.mp3"

// station has c add a Station, in folder unless it is 0.
func (c *client) station(name, url string, folder int64) stationBody {
	c.t.Helper()
	body := map[string]any{"name": name, "url": url}
	if folder != 0 {
		body["folderId"] = folder
	}
	res := c.do(http.MethodPost, "/api/v1/stations", mustJSON(body))
	if res.Code != http.StatusCreated {
		c.t.Fatalf("add Station %q: status = %d, body %s", name, res.Code, res.Body)
	}
	return decodeAs[stationBody](c.t, res)
}

// contents returns what the folder holds, or the top of the Library for 0.
func (h *host) contents(folder int64) contentsBody {
	h.t.Helper()
	target := "/api/v1/library"
	if folder != 0 {
		target += fmt.Sprintf("?folder=%d", folder)
	}
	res := h.owner.do(http.MethodGet, target, "")
	if res.Code != http.StatusOK {
		h.t.Fatalf("GET %s: status = %d, body %s", target, res.Code, res.Body)
	}
	return decodeAs[contentsBody](h.t, res)
}

func TestAStationIsAddedToAFolderWithoutDownloadingAnything(t *testing.T) {
	h := newHost(t)
	radio := h.owner.folder("Radio", 0)

	s := h.owner.station("  Radio Paradise  ", radioURL, radio.ID)
	if s.Name != "Radio Paradise" || s.URL != radioURL || s.FolderID == nil || *s.FolderID != radio.ID ||
		s.AddedBy == nil || s.AddedBy.Username != "alice" {
		t.Errorf("added %+v, want Radio Paradise in Radio, added by alice", s)
	}
	got := h.contents(radio.ID)
	if len(got.Stations) != 1 || got.Stations[0].ID != s.ID || len(got.Tracks) != 0 {
		t.Errorf("Radio holds %+v, want the Station and no Track", got)
	}
	if top := h.contents(0); len(top.Stations) != 0 {
		t.Errorf("the top holds Stations %+v, want none", top.Stations)
	}
	if blobs := h.blobNames(); len(blobs) != 0 {
		t.Errorf("blob store holds %v, want nothing: a Station is never downloaded", blobs)
	}
}

func TestAddingAStationNeedsLibraryAddAndAnHTTPLink(t *testing.T) {
	h := newHost(t)
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"a blank name", `{"name":" ","url":"` + radioURL + `"}`, http.StatusBadRequest},
		{"no link", `{"name":"Radio"}`, http.StatusBadRequest},
		{"a local file", `{"name":"Radio","url":"file:///etc/passwd"}`, http.StatusBadRequest},
		{"another scheme", `{"name":"Radio","url":"rtmp://radio.example.org/live"}`, http.StatusBadRequest},
		{"a link without a host", `{"name":"Radio","url":"http:///live"}`, http.StatusBadRequest},
		{"a missing folder", `{"name":"Radio","url":"` + radioURL + `","folderId":999}`, http.StatusNotFound},
	} {
		if res := h.owner.do(http.MethodPost, "/api/v1/stations", tc.body); res.Code != tc.want {
			t.Errorf("%s: status = %d, want %d (body %s)", tc.name, res.Code, tc.want, res.Body)
		}
	}

	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Listener"), bobUser))
	if res := bob.do(http.MethodPost, "/api/v1/stations", `{"name":"Radio","url":"`+radioURL+`"}`); res.Code != http.StatusForbidden {
		t.Errorf("a Listener adds a Station: status = %d, want 403", res.Code)
	}
	carol, carolUser := h.addUser("carol")
	h.grant(toUser(h.role("Curator"), carolUser))
	if s := carol.station("Radio", "http://radio.example.org:8000/stream", 0); s.AddedBy == nil || s.AddedBy.Username != "carol" {
		t.Errorf("a Curator adds %+v, want it added by carol", s)
	}
}

func stationJSON(id int64) string { return fmt.Sprintf(`{"stationId":%d}`, id) }

func TestAStationPlaysAndIsQueuedLikeATrack(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A")
	s := h.owner.station("Radio Paradise", radioURL, 0)

	h.mustDo(http.MethodPost, base+"/play", stationJSON(s.ID))
	in := h.get(id)
	if p := in.Status.Playing; p == nil || p.ID != s.ID || p.Title != "Radio Paradise" || !p.Station {
		t.Fatalf("playing %+v, want the Station", p)
	}
	h.mustDo(http.MethodPost, base+"/queue", trackJSON(tr["A"]))
	h.mustDo(http.MethodPost, base+"/queue/front", stationJSON(s.ID))
	if q := h.queue(id); titles(q) != "Radio Paradise,A" || !q[0].Track.Station || q[1].Track.Station {
		t.Errorf("queue = %+v, want the Station, then A", q)
	}
	// A rename reaches the queued copy, as it does for a Track.
	h.mustDo(http.MethodPatch, fmt.Sprintf("/api/v1/stations/%d", s.ID), `{"name":"RP"}`)
	if q := h.queue(id); titles(q) != "RP,A" {
		t.Errorf("after the rename: queue = %s, want RP,A", titles(q))
	}
	if res := h.owner.do(http.MethodPost, base+"/seek", `{"positionMs":0}`); res.Code != http.StatusConflict {
		t.Errorf("seek in a Station: status = %d, want 409", res.Code)
	}
	for _, path := range []string{"/play", "/queue"} {
		if res := h.owner.do(http.MethodPost, base+path, stationJSON(999)); res.Code != http.StatusNotFound {
			t.Errorf("%s a missing Station: status = %d, want 404", path, res.Code)
		}
	}
	if blobs := h.blobNames(); len(blobs) != 1 {
		t.Errorf("blob store holds %v, want only A: a Station is never downloaded or cached", blobs)
	}
}

func TestAStationIsRenamedRelinkedMovedAndDeletedByWhoMay(t *testing.T) {
	h := newHost(t)
	jazz := h.owner.folder("Jazz", 0)
	carol, carolUser := h.addUser("carol")
	h.grant(toUser(h.role("Curator"), carolUser))
	mine := carol.station("Mine", radioURL, 0)
	theirs := h.owner.station("Theirs", radioURL, 0)

	path := fmt.Sprintf("/api/v1/stations/%d", mine.ID)
	res := carol.do(http.MethodPatch, path, `{"name":"FIP","url":"https://fip.example.org/aac"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("edit own: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[stationBody](t, res); got.Name != "FIP" || got.URL != "https://fip.example.org/aac" {
		t.Errorf("edited %+v, want FIP on its new link", got)
	}
	theirPath := fmt.Sprintf("/api/v1/stations/%d", theirs.ID)
	for _, tc := range []struct {
		name, method, path, body string
		want                     int
	}{
		{"edit theirs", http.MethodPatch, theirPath, `{"name":"X"}`, http.StatusForbidden},
		{"move without organise folders", http.MethodPatch, path, mustJSON(map[string]any{"folderId": jazz.ID}), http.StatusForbidden},
		{"a bad link", http.MethodPatch, path, `{"url":"file:///etc/passwd"}`, http.StatusBadRequest},
		{"delete theirs", http.MethodDelete, theirPath, "", http.StatusForbidden},
		{"edit a missing one", http.MethodPatch, "/api/v1/stations/999", `{"name":"X"}`, http.StatusNotFound},
	} {
		if res := carol.do(tc.method, tc.path, tc.body); res.Code != tc.want {
			t.Errorf("%s: status = %d, want %d (body %s)", tc.name, res.Code, tc.want, res.Body)
		}
	}

	res = h.owner.do(http.MethodPatch, theirPath, mustJSON(map[string]any{"folderId": jazz.ID}))
	if got := decodeAs[stationBody](t, res); res.Code != http.StatusOK || got.FolderID == nil || *got.FolderID != jazz.ID {
		t.Errorf("move: status = %d, got %+v, want it in Jazz", res.Code, got)
	}
	if res := carol.do(http.MethodDelete, path, ""); res.Code != http.StatusNoContent {
		t.Errorf("delete own: status = %d, body %s", res.Code, res.Body)
	}
	if top := h.contents(0); len(top.Stations) != 0 {
		t.Errorf("the top holds %+v, want the deleted Station gone", top.Stations)
	}
	if in := h.contents(jazz.ID); len(in.Stations) != 1 || in.Stations[0].ID != theirs.ID {
		t.Errorf("Jazz holds %+v, want Theirs", in.Stations)
	}
}

func TestDeletingAFolderDeletesItsStationsAndTheyLeaveEveryQueue(t *testing.T) {
	h := newHost(t)
	id, base, _ := h.connectedWithTracks()
	radio := h.owner.folder("Radio", 0)
	s := h.owner.station("Radio Paradise", radioURL, radio.ID)
	other := h.owner.station("FIP", radioURL, 0)
	h.mustDo(http.MethodPost, base+"/play", stationJSON(other.ID))
	h.mustDo(http.MethodPost, base+"/queue", stationJSON(s.ID))

	res := h.owner.do(http.MethodPost, "/api/v1/library/delete", mustJSON(map[string]any{"folderIds": []int64{radio.ID}, "dryRun": true}))
	if got := decode(t, res); got["stations"] != float64(1) || got["tracks"] != float64(0) {
		t.Errorf("dry run = %v, want 1 Station and no Track", got)
	}
	// A Curator may delete only the Stations they added.
	carol, carolUser := h.addUser("carol")
	h.grant(toUser(h.role("Curator"), carolUser))
	res = carol.do(http.MethodPost, "/api/v1/library/delete", mustJSON(map[string]any{"stationIds": []int64{s.ID}}))
	if got := decode(t, res); res.Code != http.StatusForbidden || len(got["blockers"].([]any)) != 1 {
		t.Errorf("a Curator deletes someone else's Station: status = %d, body %v, want 403 naming it", res.Code, got)
	}

	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/folders/%d", radio.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete the folder: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPost, base+"/play", stationJSON(s.ID)); res.Code != http.StatusNotFound {
		t.Errorf("play the deleted Station: status = %d, want 404", res.Code)
	}
	if q := h.queue(id); len(q) != 0 {
		t.Errorf("queue = %+v, want the deleted Station gone", q)
	}
}
