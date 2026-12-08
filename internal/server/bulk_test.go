package server_test

import (
	"net/http"
	"strconv"
	"testing"
)

// movedBody is what a bulk move answers: each item moved, with the folder
// it was in.
type movedBody struct {
	Folders []struct {
		ID   int64  `json:"id"`
		From *int64 `json:"from"`
	} `json:"folders"`
	Tracks []struct {
		ID   int64  `json:"id"`
		From *int64 `json:"from"`
	} `json:"tracks"`
}

// items is a bulk request's body: folder and Track IDs, and the rest.
func items(folders, tracks []int64, rest map[string]any) string {
	body := map[string]any{"folderIds": folders, "trackIds": tracks}
	for k, v := range rest {
		body[k] = v
	}
	return mustJSON(body)
}

// folderOf is the folder a Track is in, 0 at the top.
func (h *host) folderOf(id int64) int64 {
	h.t.Helper()
	for _, t := range h.tracks() {
		if t.ID == id {
			if t.FolderID == nil {
				return 0
			}
			return *t.FolderID
		}
	}
	h.t.Fatalf("no Track %d", id)
	return 0
}

func TestFoldersAndTracksMoveTogetherKeepingWhatIsNestedInThem(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	indie := h.owner.folder("Indie", rock.ID)
	jazz := h.owner.folder("Jazz", 0)
	archive := h.owner.folder("Archive", 0)
	_, inIndie, _ := h.owner.uploadTo(indie.ID, upload{"a.mp3", "a"})
	_, inJazz, _ := h.owner.uploadTo(jazz.ID, upload{"b.mp3", "b"})
	_, atTop, _ := h.owner.upload(upload{"c.mp3", "c"})

	// Indie and its Track are listed too, but stay inside Rock.
	res := h.owner.do(http.MethodPost, "/api/v1/library/move", items(
		[]int64{rock.ID, indie.ID}, []int64{inIndie[0].ID, inJazz[0].ID, atTop[0].ID},
		map[string]any{"target": archive.ID}))
	if res.Code != http.StatusOK {
		t.Fatalf("move: status = %d, body %s", res.Code, res.Body)
	}
	moved := decodeAs[movedBody](t, res)
	if len(moved.Folders) != 1 || moved.Folders[0].ID != rock.ID || moved.Folders[0].From != nil {
		t.Errorf("moved folders = %+v, want Rock from the top", moved.Folders)
	}
	if len(moved.Tracks) != 2 || moved.Tracks[0].ID != inJazz[0].ID || *moved.Tracks[0].From != jazz.ID ||
		moved.Tracks[1].ID != atTop[0].ID || moved.Tracks[1].From != nil {
		t.Errorf("moved Tracks = %+v, want b from Jazz and c from the top", moved.Tracks)
	}

	got := h.folders()
	if parentOf(got["Rock"]) != archive.ID || parentOf(got["Indie"]) != rock.ID {
		t.Errorf("folders = %+v, want Rock in Archive and Indie still in Rock", got)
	}
	for id, want := range map[int64]int64{inIndie[0].ID: indie.ID, inJazz[0].ID: archive.ID, atTop[0].ID: archive.ID} {
		if f := h.folderOf(id); f != want {
			t.Errorf("Track %d is in folder %d, want %d", id, f, want)
		}
	}

	// Back to the top.
	res = h.owner.do(http.MethodPost, "/api/v1/library/move", items(nil, []int64{atTop[0].ID}, map[string]any{"target": nil}))
	if res.Code != http.StatusOK || h.folderOf(atTop[0].ID) != 0 {
		t.Errorf("move to the top: status = %d, body %s", res.Code, res.Body)
	}
}

func TestABulkMoveIsAllOrNothing(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	indie := h.owner.folder("Indie", rock.ID)
	jazz := h.owner.folder("Jazz", 0)
	h.owner.folder("jazz", indie.ID)
	_, top, _ := h.owner.upload(upload{"a.mp3", "a"})

	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{"into itself", items([]int64{jazz.ID, rock.ID}, []int64{top[0].ID}, map[string]any{"target": rock.ID}), http.StatusConflict},
		{"into its subfolder", items([]int64{rock.ID}, []int64{top[0].ID}, map[string]any{"target": indie.ID}), http.StatusConflict},
		{"name taken there", items([]int64{jazz.ID}, []int64{top[0].ID}, map[string]any{"target": indie.ID}), http.StatusConflict},
		{"missing Track", items(nil, []int64{top[0].ID, 999}, map[string]any{"target": jazz.ID}), http.StatusNotFound},
		{"missing folder", items([]int64{999}, []int64{top[0].ID}, map[string]any{"target": jazz.ID}), http.StatusNotFound},
		{"missing target", items(nil, []int64{top[0].ID}, map[string]any{"target": 999}), http.StatusNotFound},
		{"no target", items(nil, []int64{top[0].ID}, nil), http.StatusBadRequest},
		{"nothing listed", items(nil, nil, map[string]any{"target": jazz.ID}), http.StatusBadRequest},
	} {
		if res := h.owner.do(http.MethodPost, "/api/v1/library/move", tc.body); res.Code != tc.want {
			t.Errorf("%s: status = %d, want %d (body %s)", tc.name, res.Code, tc.want, res.Body)
		}
		got := h.folders()
		if got["Jazz"].ParentID != nil || got["Rock"].ParentID != nil || h.folderOf(top[0].ID) != 0 {
			t.Fatalf("%s: something moved: %+v", tc.name, got)
		}
	}
}

func TestMovingInBulkNeedsOrganiseFolders(t *testing.T) {
	h := newHost(t)
	listener, u := h.addUser("lee")
	h.grant(toUser(h.role("Listener"), u))
	_, top, _ := h.owner.upload(upload{"a.mp3", "a"})
	jazz := h.owner.folder("Jazz", 0)
	res := listener.do(http.MethodPost, "/api/v1/library/move", items(nil, []int64{top[0].ID}, map[string]any{"target": jazz.ID}))
	if res.Code != http.StatusForbidden || h.folderOf(top[0].ID) != 0 {
		t.Errorf("a Listener moves: status = %d, want 403", res.Code)
	}
}

// deletionBody is what a dry-run delete answers, and a refused one: how
// much would go, some names, and the Tracks the caller may not delete.
type deletionBody struct {
	Error    string   `json:"error"`
	Folders  int      `json:"folders"`
	Tracks   int      `json:"tracks"`
	Names    []string `json:"names"`
	Blockers []struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	} `json:"blockers"`
}

func dryRun(folders, tracks []int64) string {
	return items(folders, tracks, map[string]any{"dryRun": true})
}

func TestABulkDeleteGoesRecursiveAndRemovesBlobsNoTrackUses(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	indie := h.owner.folder("Indie", rock.ID)
	h.owner.folder("Jazz", 0)
	h.owner.uploadTo(rock.ID, upload{"a.mp3", "a"})
	_, inIndie, _ := h.owner.uploadTo(indie.ID, upload{"b.mp3", "shared"}, upload{"c.mp3", "c"})
	_, top, _ := h.owner.upload(upload{"d.mp3", "d"}, upload{"e.mp3", "shared"})

	// Indie and a Track in it are listed as well as Rock: each goes once.
	folders, tracks := []int64{rock.ID, indie.ID}, []int64{inIndie[0].ID, top[0].ID}
	res := h.owner.do(http.MethodPost, "/api/v1/library/delete", dryRun(folders, tracks))
	if res.Code != http.StatusOK {
		t.Fatalf("dry run: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[deletionBody](t, res); got.Folders != 2 || got.Tracks != 4 ||
		len(got.Names) != 2 || got.Names[0] != "Rock" || got.Names[1] != top[0].Title || len(got.Blockers) != 0 {
		t.Errorf("dry run = %+v, want 2 folders and 4 Tracks, Rock and %s named", got, top[0].Title)
	}
	if len(h.tracks()) != 5 || len(h.folders()) != 3 {
		t.Fatal("the dry run deleted something")
	}

	if res := h.owner.do(http.MethodPost, "/api/v1/library/delete", items(folders, tracks, nil)); res.Code != http.StatusNoContent {
		t.Fatalf("delete: status = %d, body %s", res.Code, res.Body)
	}
	if got := h.folders(); len(got) != 1 {
		t.Errorf("folders = %+v, want only Jazz", got)
	}
	if got := h.tracks(); len(got) != 1 || got[0].ID != top[1].ID {
		t.Errorf("tracks = %+v, want only e", got)
	}
	if names := h.blobNames(); len(names) != 1 || names[0] != sha("shared") {
		t.Errorf("blob store holds %v, want only the blob e still uses", names)
	}
}

func TestDeletingAFolderTakesItsTracksOutOfEveryQueue(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A", "B")
	rock := h.owner.folder("Rock", 0)
	h.mustDo(http.MethodPost, "/api/v1/library/move", items(nil, []int64{tr["A"]}, map[string]any{"target": rock.ID}))
	h.mustDo(http.MethodPost, base+"/play", trackJSON(tr["B"]))
	h.mustDo(http.MethodPost, base+"/queue", trackJSON(tr["A"]))
	h.mustDo(http.MethodPost, base+"/queue", trackJSON(tr["B"]))

	h.mustDo(http.MethodDelete, "/api/v1/folders/"+itoa(rock.ID), "")
	if q := h.queue(id); titles(q) != "B" {
		t.Errorf("Queue = %s, want B without A", titles(q))
	}
}

// organiser returns a User who may organise folders and delete only the
// Tracks they added.
func organiser(h *host) *client {
	h.t.Helper()
	res := h.owner.do(http.MethodPost, "/api/v1/roles", mustJSON(map[string]any{
		"name": "Organiser", "permissions": []string{"library.view", "library.add", "library.folders", "library.delete.own"},
	}))
	if res.Code != http.StatusCreated {
		h.t.Fatalf("create Role: status = %d, body %s", res.Code, res.Body)
	}
	c, u := h.addUser("olga")
	h.grant(toUser(h.role("Organiser"), u))
	return c
}

func TestABulkDeleteNamesTheTracksTheCallerMayNotDeleteAndChangesNothing(t *testing.T) {
	h := newHost(t)
	olga := organiser(h)
	rock := olga.folder("Rock", 0)
	indie := olga.folder("Indie", rock.ID)
	olga.uploadTo(rock.ID, upload{"mine.mp3", "mine"})
	_, theirs, _ := h.owner.uploadTo(indie.ID, upload{"theirs.mp3", "theirs"})
	_, mineAtTop, _ := olga.upload(upload{"top.mp3", "top"})
	folders, tracks := []int64{rock.ID}, []int64{mineAtTop[0].ID}

	res := olga.do(http.MethodPost, "/api/v1/library/delete", dryRun(folders, tracks))
	got := decodeAs[deletionBody](t, res)
	if res.Code != http.StatusOK || got.Folders != 2 || got.Tracks != 3 ||
		len(got.Blockers) != 1 || got.Blockers[0].ID != theirs[0].ID || got.Blockers[0].Title != theirs[0].Title {
		t.Errorf("dry run: status = %d, %+v; want the owner's Track blocking", res.Code, got)
	}

	res = olga.do(http.MethodPost, "/api/v1/library/delete", items(folders, tracks, nil))
	got = decodeAs[deletionBody](t, res)
	if res.Code != http.StatusForbidden || got.Error == "" || len(got.Blockers) != 1 || got.Blockers[0].ID != theirs[0].ID {
		t.Errorf("delete: status = %d, %+v; want 403 naming the owner's Track", res.Code, got)
	}
	if len(h.tracks()) != 3 || len(h.folders()) != 2 {
		t.Error("a refused delete changed something")
	}
	// The single-folder delete answers the same way.
	res = olga.do(http.MethodDelete, "/api/v1/folders/"+itoa(rock.ID), "")
	if got := decodeAs[deletionBody](t, res); res.Code != http.StatusForbidden || len(got.Blockers) != 1 {
		t.Errorf("delete the folder: status = %d, %+v; want 403 naming the owner's Track", res.Code, got)
	}

	// With the owner's Track gone, everything left is Olga's.
	h.mustDo(http.MethodDelete, "/api/v1/tracks/"+itoa(theirs[0].ID), "")
	if res := olga.do(http.MethodPost, "/api/v1/library/delete", items(folders, tracks, nil)); res.Code != http.StatusNoContent {
		t.Errorf("delete her own: status = %d, body %s", res.Code, res.Body)
	}
	if len(h.tracks()) != 0 || len(h.folders()) != 0 {
		t.Error("her folders and Tracks are still there")
	}
}

func TestDeletingFoldersInBulkNeedsOrganiseFolders(t *testing.T) {
	h := newHost(t)
	res := h.owner.do(http.MethodPost, "/api/v1/roles", mustJSON(map[string]any{
		"name": "Deleter", "permissions": []string{"library.view", "library.add", "library.delete.own"},
	}))
	if res.Code != http.StatusCreated {
		t.Fatalf("create Role: status = %d, body %s", res.Code, res.Body)
	}
	dee, u := h.addUser("dee")
	h.grant(toUser(h.role("Deleter"), u))
	rock := h.owner.folder("Rock", 0)
	_, mine, _ := dee.upload(upload{"a.mp3", "a"})

	if res := dee.do(http.MethodPost, "/api/v1/library/delete", items([]int64{rock.ID}, []int64{mine[0].ID}, nil)); res.Code != http.StatusForbidden {
		t.Errorf("delete a folder without organise folders: status = %d, want 403", res.Code)
	}
	if len(h.folders()) != 1 || len(h.tracks()) != 1 {
		t.Fatal("a refused delete changed something")
	}
	if res := dee.do(http.MethodPost, "/api/v1/library/delete", items(nil, []int64{mine[0].ID}, nil)); res.Code != http.StatusNoContent {
		t.Errorf("delete her own Track in bulk: status = %d, body %s", res.Code, res.Body)
	}
}

func TestABulkDeleteOfSomethingMissingChangesNothing(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	for _, body := range []string{
		items([]int64{rock.ID, 999}, nil, nil),
		items([]int64{rock.ID}, []int64{999}, nil),
	} {
		if res := h.owner.do(http.MethodPost, "/api/v1/library/delete", body); res.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", body, res.Code)
		}
	}
	if res := h.owner.do(http.MethodPost, "/api/v1/library/delete", items(nil, nil, nil)); res.Code != http.StatusBadRequest {
		t.Errorf("delete nothing: status = %d, want 400", res.Code)
	}
	if len(h.folders()) != 1 {
		t.Error("Rock is gone")
	}
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }
