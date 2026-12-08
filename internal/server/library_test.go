package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type folderBody struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	ParentID *int64 `json:"parentId"`
}

// folder has c create a folder, in parent unless it is 0.
func (c *client) folder(name string, parent int64) folderBody {
	c.t.Helper()
	body := map[string]any{"name": name}
	if parent != 0 {
		body["parentId"] = parent
	}
	res := c.do(http.MethodPost, "/api/v1/folders", mustJSON(body))
	if res.Code != http.StatusCreated {
		c.t.Fatalf("create folder %q: status = %d, body %s", name, res.Code, res.Body)
	}
	return decodeAs[folderBody](c.t, res)
}

func (h *host) folders() map[string]folderBody {
	h.t.Helper()
	res := h.owner.do(http.MethodGet, "/api/v1/folders", "")
	if res.Code != http.StatusOK {
		h.t.Fatalf("list folders: status = %d, body %s", res.Code, res.Body)
	}
	out := map[string]folderBody{}
	for _, f := range decodeAs[[]folderBody](h.t, res) {
		out[f.Name] = f
	}
	return out
}

func parentOf(f folderBody) int64 {
	if f.ParentID == nil {
		return 0
	}
	return *f.ParentID
}

func TestFoldersAreCreatedRenamedNestedAndMoved(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	indie := h.owner.folder("Indie", rock.ID)
	jazz := h.owner.folder("Jazz", 0)

	if got := h.folders(); len(got) != 3 || parentOf(got["Indie"]) != rock.ID || got["Rock"].ParentID != nil {
		t.Fatalf("folders = %+v, want Rock and Jazz at the top, Indie in Rock", got)
	}

	path := fmt.Sprintf("/api/v1/folders/%d", indie.ID)
	if res := h.owner.do(http.MethodPatch, path, `{"name":"Indie Rock"}`); res.Code != http.StatusOK {
		t.Fatalf("rename: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPatch, path, mustJSON(map[string]any{"parentId": jazz.ID})); res.Code != http.StatusOK {
		t.Fatalf("move: status = %d, body %s", res.Code, res.Body)
	}
	got := h.folders()
	if f, ok := got["Indie Rock"]; !ok || parentOf(f) != jazz.ID {
		t.Errorf("after rename and move: folders = %+v, want Indie Rock in Jazz", got)
	}
	// Renaming leaves the folder where it is; null moves it to the top.
	if res := h.owner.do(http.MethodPatch, path, `{"parentId":null}`); res.Code != http.StatusOK {
		t.Fatalf("move to the top: status = %d, body %s", res.Code, res.Body)
	}
	if f := h.folders()["Indie Rock"]; f.ParentID != nil {
		t.Errorf("after moving to the top: parent = %d, want none", parentOf(f))
	}
}

func TestFoldersRefuseNonsense(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	indie := h.owner.folder("Indie", rock.ID)
	h.owner.folder("Jazz", 0)

	for _, tc := range []struct {
		name, method, path, body string
		want                     int
	}{
		{"a blank name", http.MethodPost, "/api/v1/folders", `{"name":"  "}`, http.StatusBadRequest},
		{"a name taken beside it", http.MethodPost, "/api/v1/folders", `{"name":"jazz"}`, http.StatusConflict},
		{"a missing parent", http.MethodPost, "/api/v1/folders", `{"name":"X","parentId":999}`, http.StatusNotFound},
		{"renaming onto a sibling", http.MethodPatch, fmt.Sprintf("/api/v1/folders/%d", rock.ID), `{"name":"Jazz"}`, http.StatusConflict},
		{"moving into itself", http.MethodPatch, fmt.Sprintf("/api/v1/folders/%d", rock.ID), mustJSON(map[string]any{"parentId": rock.ID}), http.StatusConflict},
		{"moving into its own subfolder", http.MethodPatch, fmt.Sprintf("/api/v1/folders/%d", rock.ID), mustJSON(map[string]any{"parentId": indie.ID}), http.StatusConflict},
		{"a missing folder", http.MethodPatch, "/api/v1/folders/999", `{"name":"X"}`, http.StatusNotFound},
	} {
		if res := h.owner.do(tc.method, tc.path, tc.body); res.Code != tc.want {
			t.Errorf("%s: status = %d, want %d (body %s)", tc.name, res.Code, tc.want, res.Body)
		}
	}
	// The same name may be used in another folder.
	h.owner.folder("Jazz", rock.ID)
}

func TestOnlyAnEmptyFolderIsDeleted(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	indie := h.owner.folder("Indie", rock.ID)
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/folders/%d", rock.ID), ""); res.Code != http.StatusConflict {
		t.Errorf("delete a folder with a subfolder: status = %d, want 409", res.Code)
	}
	h.owner.uploadTo(indie.ID, upload{"a.mp3", "music"})
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/folders/%d", indie.ID), ""); res.Code != http.StatusConflict {
		t.Errorf("delete a folder with a Track: status = %d, want 409", res.Code)
	}

	jazz := h.owner.folder("Jazz", 0)
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/folders/%d", jazz.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete an empty folder: status = %d, body %s", res.Code, res.Body)
	}
	if _, ok := h.folders()["Jazz"]; ok {
		t.Error("the deleted folder is still listed")
	}
}

func TestUploadsGoIntoAFolderAndTracksMoveBetweenFolders(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	jazz := h.owner.folder("Jazz", 0)

	code, got, body := h.owner.uploadTo(rock.ID, upload{"a.mp3", "a"}, upload{"b.mp3", "b"})
	if code != http.StatusCreated || len(got) != 2 {
		t.Fatalf("upload into Rock: status = %d, body %s", code, body)
	}
	for _, tr := range got {
		if tr.FolderID == nil || *tr.FolderID != rock.ID {
			t.Errorf("uploaded %+v, want it in Rock", tr)
		}
	}
	if code, _, _ := h.owner.uploadTo(999, upload{"c.mp3", "c"}); code != http.StatusNotFound {
		t.Errorf("upload into a missing folder: status = %d, want 404", code)
	}
	if len(h.blobNames()) != 2 {
		t.Errorf("blob store holds %v, want only the two uploads into Rock", h.blobNames())
	}

	path := fmt.Sprintf("/api/v1/tracks/%d", got[0].ID)
	res := h.owner.do(http.MethodPatch, path, mustJSON(map[string]any{"folderId": jazz.ID}))
	if res.Code != http.StatusOK {
		t.Fatalf("move: status = %d, body %s", res.Code, res.Body)
	}
	if moved := decodeAs[trackBody](t, res); moved.FolderID == nil || *moved.FolderID != jazz.ID {
		t.Errorf("moved Track = %+v, want it in Jazz", moved)
	}
	if res := h.owner.do(http.MethodPatch, path, `{"folderId":null}`); res.Code != http.StatusOK {
		t.Fatalf("move to the top: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPatch, path, `{"folderId":999}`); res.Code != http.StatusNotFound {
		t.Errorf("move into a missing folder: status = %d, want 404", res.Code)
	}
	for _, tr := range h.tracks() {
		if tr.ID == got[0].ID && tr.FolderID != nil {
			t.Errorf("Track = %+v, want it at the top", tr)
		}
	}
}

func TestOrganisingFoldersNeedsItsPermission(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	_, tracks, _ := h.owner.upload(upload{"a.mp3", "a"})
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Curator"), bobUser))

	if res := bob.do(http.MethodGet, "/api/v1/folders", ""); res.Code != http.StatusOK {
		t.Errorf("a Curator lists folders: status = %d", res.Code)
	}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/folders", `{"name":"Mine"}`},
		{http.MethodPatch, fmt.Sprintf("/api/v1/folders/%d", rock.ID), `{"name":"Mine"}`},
		{http.MethodDelete, fmt.Sprintf("/api/v1/folders/%d", rock.ID), ""},
		{http.MethodPatch, fmt.Sprintf("/api/v1/tracks/%d", tracks[0].ID), mustJSON(map[string]any{"folderId": rock.ID})},
	} {
		if res := bob.do(tc.method, tc.path, tc.body); res.Code != http.StatusForbidden {
			t.Errorf("%s %s without organise folders: status = %d, want 403", tc.method, tc.path, res.Code)
		}
	}
	// Adding to the Library is enough to upload into an existing folder.
	if code, _, body := bob.uploadTo(rock.ID, upload{"b.mp3", "b"}); code != http.StatusCreated {
		t.Errorf("a Curator uploads into a folder: status = %d, body %s", code, body)
	}
}

func TestMetadataEditsGoToTheDatabaseNotTheBlob(t *testing.T) {
	h := newHost(t)
	const audio = "tags:Wrong Title|Wrong Band|Wrong Album"
	_, got, _ := h.owner.upload(upload{"a.flac", audio})
	path := fmt.Sprintf("/api/v1/tracks/%d", got[0].ID)

	res := h.owner.do(http.MethodPatch, path, `{"title":" Right Title ","artist":"Right Band","album":""}`)
	if res.Code != http.StatusOK {
		t.Fatalf("edit: status = %d, body %s", res.Code, res.Body)
	}
	if e := decodeAs[trackBody](t, res); e.Title != "Right Title" || e.Artist != "Right Band" || e.Album != "" {
		t.Errorf("edited Track = %+v, want the new title and artist and no album", e)
	}
	if l := h.tracks()[0]; l.Title != "Right Title" || l.Artist != "Right Band" {
		t.Errorf("listed Track = %+v, want the edit kept", l)
	}
	b, err := os.ReadFile(filepath.Join(h.blobs, sha(audio)))
	if err != nil || string(b) != audio {
		t.Errorf("blob = %q, %v; want it unchanged", b, err)
	}

	for _, bad := range []string{`{"title":"  "}`, `{"artist":` + mustJSON(strings.Repeat("x", 256)) + `}`, `[]`} {
		if res := h.owner.do(http.MethodPatch, path, bad); res.Code != http.StatusBadRequest {
			t.Errorf("edit %s: status = %d, want 400", bad, res.Code)
		}
	}
	if res := h.owner.do(http.MethodPatch, "/api/v1/tracks/999", `{"title":"X"}`); res.Code != http.StatusNotFound {
		t.Errorf("edit a missing Track: status = %d, want 404", res.Code)
	}
}

// curatorAndEditor returns a Curator (edit and delete own) and a User
// holding edit and delete any, each with a Track they uploaded.
func curatorAndEditor(t *testing.T, h *host) (curator, editor *client, curatorTrack, editorTrack int64) {
	t.Helper()
	curator, cu := h.addUser("carol")
	h.grant(toUser(h.role("Curator"), cu))
	editor, eu := h.addUser("ed")
	h.grant(toUser(h.role("Curator"), eu))
	res := h.owner.do(http.MethodPost, "/api/v1/roles", mustJSON(map[string]any{
		"name": "Editor", "permissions": []string{"library.edit.any", "library.delete.any"},
	}))
	if res.Code != http.StatusCreated {
		t.Fatalf("create Role: status = %d, body %s", res.Code, res.Body)
	}
	h.grant(toUser(h.role("Editor"), eu))
	_, ct, _ := curator.upload(upload{"c.mp3", "carol's"})
	_, et, _ := editor.upload(upload{"e.mp3", "ed's"})
	return curator, editor, ct[0].ID, et[0].ID
}

func TestEditingAndDeletingOwnOrAnyTrack(t *testing.T) {
	h := newHost(t)
	curator, editor, carols, eds := curatorAndEditor(t, h)
	path := func(id int64) string { return fmt.Sprintf("/api/v1/tracks/%d", id) }

	if res := curator.do(http.MethodPatch, path(carols), `{"title":"Mine"}`); res.Code != http.StatusOK {
		t.Errorf("a Curator edits their own Track: status = %d, body %s", res.Code, res.Body)
	}
	if res := curator.do(http.MethodPatch, path(eds), `{"title":"Theirs"}`); res.Code != http.StatusForbidden {
		t.Errorf("a Curator edits someone else's Track: status = %d, want 403", res.Code)
	}
	if res := curator.do(http.MethodDelete, path(eds), ""); res.Code != http.StatusForbidden {
		t.Errorf("a Curator deletes someone else's Track: status = %d, want 403", res.Code)
	}
	if res := editor.do(http.MethodPatch, path(carols), `{"artist":"Fixed"}`); res.Code != http.StatusOK {
		t.Errorf("edit any: status = %d, body %s", res.Code, res.Body)
	}
	if res := editor.do(http.MethodDelete, path(carols), ""); res.Code != http.StatusNoContent {
		t.Errorf("delete any: status = %d, body %s", res.Code, res.Body)
	}
	if res := curator.do(http.MethodDelete, path(eds), ""); res.Code != http.StatusForbidden {
		t.Errorf("a Curator deletes someone else's Track: status = %d, want 403", res.Code)
	}

	_, mine, _ := curator.upload(upload{"c2.mp3", "carol's again"})
	if res := curator.do(http.MethodDelete, path(mine[0].ID), ""); res.Code != http.StatusNoContent {
		t.Errorf("a Curator deletes their own Track: status = %d, body %s", res.Code, res.Body)
	}
	if n := len(h.tracks()); n != 1 {
		t.Errorf("tracks = %d after two deletes, want only Ed's", n)
	}
	if res := editor.do(http.MethodDelete, path(mine[0].ID), ""); res.Code != http.StatusNotFound {
		t.Errorf("delete a deleted Track: status = %d, want 404", res.Code)
	}
}

func TestABlobIsRemovedWithTheLastTrackOnIt(t *testing.T) {
	h := newHost(t)
	_, first, _ := h.owner.upload(upload{"a.mp3", "shared"})
	_, second, _ := h.owner.upload(upload{"b.mp3", "shared"})
	h.owner.upload(upload{"c.mp3", "other"})

	h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/tracks/%d", first[0].ID), "")
	if names := h.blobNames(); len(names) != 2 {
		t.Fatalf("blob store holds %v, want the shared blob kept for the other Track", names)
	}
	h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/tracks/%d", second[0].ID), "")
	if names := h.blobNames(); len(names) != 1 || names[0] != sha("other") {
		t.Errorf("blob store holds %v, want only the other Track's blob", names)
	}
}

func TestTracksRememberWhoAddedThem(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Curator"), bobUser))
	bob.upload(upload{"a.mp3", "a"})

	got := h.tracks()
	if len(got) != 1 || got[0].AddedBy == nil || got[0].AddedBy.ID != bobUser.ID || got[0].AddedBy.Username != "bob" {
		t.Fatalf("tracks = %+v, want added by bob", got)
	}
	h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/users/%d", bobUser.ID), "")
	if got := h.tracks(); got[0].AddedBy != nil {
		t.Errorf("after bob is deleted: added by %+v, want nobody", got[0].AddedBy)
	}
}

func TestTheLibraryIsSearchedByEveryWord(t *testing.T) {
	h := newHost(t)
	h.owner.upload(
		upload{"a.flac", "tags:Blue Monday|New Order|Power"},
		upload{"b.flac", "tags:Ceremony|New Order|Singles"},
		upload{"c.flac", "tags:Monday Morning|Someone|Other"},
	)
	res := h.owner.do(http.MethodGet, "/api/v1/tracks?q="+url.QueryEscape("monday ORDER"), "")
	if res.Code != http.StatusOK {
		t.Fatalf("search: status = %d", res.Code)
	}
	if got := decodeAs[[]trackBody](t, res); len(got) != 1 || got[0].Title != "Blue Monday" {
		t.Errorf("search = %+v, want only Blue Monday", got)
	}
}

func TestCoverArtIsServedAsAnImage(t *testing.T) {
	h := newHost(t)
	_, got, _ := h.owner.upload(upload{"a.mp3", "cover:png"}, upload{"b.mp3", "plain"}, upload{"c.mp3", "cover:html"})
	if !got[0].HasCover || got[1].HasCover {
		t.Fatalf("uploads = %+v, want only the first with cover art", got)
	}
	cover := func(id int64, header ...string) *httptest.ResponseRecorder {
		return h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/tracks/%d/cover", id), "", header...)
	}

	res := cover(got[0].ID)
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(res.Body.String(), "\x89PNG") {
		t.Fatalf("cover: status = %d, type %q", res.Code, res.Header().Get("Content-Type"))
	}
	etag := res.Header().Get("ETag")
	if etag == "" {
		t.Error("the cover has no ETag")
	}
	if res := cover(got[0].ID, "If-None-Match", etag); res.Code != http.StatusNotModified {
		t.Errorf("cover again with its ETag: status = %d, want 304", res.Code)
	}
	if res := cover(got[1].ID); res.Code != http.StatusNotFound {
		t.Errorf("cover of a Track without: status = %d, want 404", res.Code)
	}
	// Whatever a file calls its cover art, only an image is served.
	if res := cover(got[2].ID); res.Code != http.StatusNotFound {
		t.Errorf("cover that isn't an image: status = %d, type %q, want 404", res.Code, res.Header().Get("Content-Type"))
	}
}
