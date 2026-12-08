package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFolderCreationCanReuseASiblingOfTheSameName(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	indie := h.owner.folder("Indie", rock.ID)
	create := func(body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		return h.owner.do(http.MethodPost, "/api/v1/folders", mustJSON(body))
	}

	res := create(map[string]any{"name": "ROCK", "reuse": true})
	if got := decodeAs[folderBody](t, res); res.Code != http.StatusOK || got.ID != rock.ID || got.Name != "Rock" {
		t.Errorf("reuse ROCK at the top: status = %d, body %s, want 200 with Rock", res.Code, res.Body)
	}
	res = create(map[string]any{"name": "indie", "parentId": rock.ID, "reuse": true})
	if got := decodeAs[folderBody](t, res); res.Code != http.StatusOK || got.ID != indie.ID {
		t.Errorf("reuse indie in Rock: status = %d, body %s, want 200 with Indie", res.Code, res.Body)
	}
	res = create(map[string]any{"name": "Indie", "reuse": true})
	if got := decodeAs[folderBody](t, res); res.Code != http.StatusCreated || got.ID == indie.ID || got.ParentID != nil {
		t.Errorf("reuse Indie at the top: status = %d, body %s, want 201 with a new folder", res.Code, res.Body)
	}
	if res := create(map[string]any{"name": "rock"}); res.Code != http.StatusConflict {
		t.Errorf("rock without reuse: status = %d, want 409", res.Code)
	}
	if res := create(map[string]any{"name": "Rock", "parentId": 999, "reuse": true}); res.Code != http.StatusNotFound {
		t.Errorf("reuse in a missing folder: status = %d, want 404", res.Code)
	}
	all := h.owner.do(http.MethodGet, "/api/v1/folders", "")
	if n := len(decodeAs[[]folderBody](t, all)); n != 3 {
		t.Errorf("folders = %s, want Rock, Indie in Rock and Indie at the top", all.Body)
	}
}

func TestTheSameFileIsntAddedTwiceToOneFolderButIsToAnother(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	_, first, _ := h.owner.uploadTo(rock.ID, upload{"song.mp3", "tags:Song|Band|"})

	code, again, body := h.owner.uploadTo(rock.ID, upload{"copy of song.mp3", "tags:Song|Band|"}, upload{"new.mp3", "tags:New|Band|"})
	if code != http.StatusCreated || len(again) != 2 {
		t.Fatalf("upload again: status = %d, body %s", code, body)
	}
	if !again[0].Duplicate || again[0].ID != first[0].ID || again[0].Title != "Song" {
		t.Errorf("the same file again = %+v, want a duplicate naming Track %d, Song", again[0], first[0].ID)
	}
	if again[1].Duplicate {
		t.Errorf("a new file = %+v, want a created Track", again[1])
	}

	code, only, body := h.owner.uploadTo(rock.ID, upload{"song.mp3", "tags:Song|Band|"})
	if code != http.StatusOK || len(only) != 1 || !only[0].Duplicate {
		t.Errorf("only a duplicate: status = %d, body %s, want 200 with the duplicate", code, body)
	}

	code, elsewhere, body := h.owner.upload(upload{"song.mp3", "tags:Song|Band|"})
	if code != http.StatusCreated || len(elsewhere) != 1 || elsewhere[0].Duplicate || elsewhere[0].ID == first[0].ID {
		t.Fatalf("the same file at the top: status = %d, body %s, want a new Track", code, body)
	}
	if n := len(h.tracks()); n != 3 {
		t.Errorf("tracks = %d, want 3: Song in Rock, New in Rock and Song at the top", n)
	}
	if names := h.blobNames(); len(names) != 2 {
		t.Errorf("blob store holds %v, want one blob each for Song and New", names)
	}
}
