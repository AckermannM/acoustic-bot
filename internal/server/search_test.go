package server_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

type searchBody struct {
	Folders []struct {
		folderBody
		Matches struct {
			Name []int `json:"name"`
		} `json:"matches"`
	} `json:"folders"`
	Tracks []struct {
		trackBody
		Matches struct {
			Title  []int `json:"title"`
			Artist []int `json:"artist"`
			Album  []int `json:"album"`
		} `json:"matches"`
	} `json:"tracks"`
	More bool `json:"more"`
}

// search has c search the Library for q.
func (c *client) search(q string) searchBody {
	c.t.Helper()
	res := c.do(http.MethodGet, "/api/v1/search?q="+url.QueryEscape(q), "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("search %q: status = %d, body %s", q, res.Code, res.Body)
	}
	return decodeAs[searchBody](c.t, res)
}

func (s searchBody) titles() []string {
	var out []string
	for _, t := range s.Tracks {
		out = append(out, t.Title)
	}
	return out
}

func (s searchBody) folderNames() []string {
	var out []string
	for _, f := range s.Folders {
		out = append(out, f.Name)
	}
	return out
}

func TestSearchFindsFoldersFirstThenTheBestTracks(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	h.owner.folder("Black Dogs", rock.ID)
	h.owner.folder("Jazz", 0)
	h.owner.upload(
		upload{"a.flac", "tags:Bleached Doors|Some Band|Coldplay Covers"},
		upload{"b.flac", "tags:Blackout Dove|Low Cards|"},
		upload{"c.flac", "tags:Black Dog|Led Zeppelin|Led Zeppelin IV"},
		upload{"d.flac", "tags:Ballad of Dogs|Blues Collective|"},
		upload{"e.flac", "tags:Ceremony|New Order|"},
	)

	got := h.owner.search("blado")
	if names := got.folderNames(); !slices.Equal(names, []string{"Black Dogs"}) {
		t.Errorf("folders = %v, want Black Dogs", names)
	}
	if titles := got.titles(); len(titles) != 4 || titles[0] != "Black Dog" || slices.Contains(titles, "Ceremony") {
		t.Errorf("tracks = %v, want Black Dog first of the four that match", titles)
	}
	if got.More {
		t.Error("more = true, want false: every match is listed")
	}
	if f := got.Folders[0]; f.ParentID == nil || *f.ParentID != rock.ID || !slices.Equal(f.Matches.Name, []int{0, 1, 2, 6, 7}) {
		t.Errorf("folder = %+v, want it in Rock with the matched letters of its name", f)
	}

	// Letters match across fields; positions count from each field's start.
	got = h.owner.search("zep dog")
	if len(got.Tracks) != 1 {
		t.Fatalf("zep dog: tracks = %v, want Black Dog", got.titles())
	}
	m := got.Tracks[0].Matches
	if !slices.Equal(m.Title, []int{6, 7, 8}) || !slices.Equal(m.Artist, []int{4, 5, 6}) || len(m.Album) != 0 || m.Album == nil {
		t.Errorf("zep dog: matches = %+v, want dog in the title and Zep in the artist", m)
	}

	if got := h.owner.search("  "); len(got.Tracks) != 0 || len(got.Folders) != 0 {
		t.Errorf("blank query = %+v, want nothing", got)
	}
}

func TestSearchFoldsCaseAndAccents(t *testing.T) {
	h := newHost(t)
	h.owner.upload(upload{"a.flac", "tags:Ace of Spades|Motörhead|"}, upload{"b.flac", "tags:Ärger|Band|"})
	if got := h.owner.search("motorhead").titles(); !slices.Equal(got, []string{"Ace of Spades"}) {
		t.Errorf("motorhead = %v, want Ace of Spades", got)
	}
	// Accents are ignored both ways: ä matches the a of Ace too, but Ä
	// matches as well and its title is shorter.
	got := h.owner.search("ä")
	if titles := got.titles(); len(titles) != 2 || titles[0] != "Ärger" || !slices.Equal(got.Tracks[0].Matches.Title, []int{0}) {
		t.Errorf("ä = %+v, want Ärger first with its first letter matched", got)
	}
}

func TestSearchListsAtMost200TracksAndSaysThereAreMore(t *testing.T) {
	h := newHost(t)
	var files []upload
	for i := 1; i <= 201; i++ {
		files = append(files, upload{fmt.Sprintf("%d.flac", i), fmt.Sprintf("tags:Song %d|Band|", i)})
	}
	if code, _, body := h.owner.upload(files...); code != http.StatusCreated {
		t.Fatalf("upload: status = %d, body %s", code, body)
	}
	got := h.owner.search("song")
	if len(got.Tracks) != 200 || !got.More {
		t.Fatalf("song: %d tracks, more = %v; want 200 and more", len(got.Tracks), got.More)
	}
	// They all match alike, so the shorter titles come first.
	if titles := got.titles(); titles[0] != "Song 1" || titles[8] != "Song 9" || titles[9] != "Song 10" || slices.Contains(titles, "Song 201") {
		t.Errorf("titles = %v, want Song 1 to Song 9 first and the longest left out", titles[:10])
	}
	if got := h.owner.search("song 201"); got.More || len(got.Tracks) == 0 || got.Tracks[0].Title != "Song 201" {
		t.Errorf("song 201 = %v, more %v; want Song 201 first", got.titles(), got.More)
	}
}

func TestSearchSeesEveryLibraryChangeAtOnce(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	_, up, _ := h.owner.upload(upload{"a.flac", "tags:Black Dog|Led Zeppelin|"})
	path := fmt.Sprintf("/api/v1/tracks/%d", up[0].ID)

	if got := h.owner.search("blado").titles(); !slices.Equal(got, []string{"Black Dog"}) {
		t.Fatalf("after upload: %v, want Black Dog", got)
	}
	h.owner.do(http.MethodPatch, path, `{"title":"Rock and Roll"}`)
	if got := h.owner.search("blado").titles(); len(got) != 0 {
		t.Errorf("after the title changed: %v, want nothing", got)
	}
	if got := h.owner.search("rock roll").titles(); !slices.Equal(got, []string{"Rock and Roll"}) {
		t.Errorf("the new title: %v, want Rock and Roll", got)
	}
	h.owner.do(http.MethodPatch, path, mustJSON(map[string]any{"folderId": rock.ID}))
	if got := h.owner.search("rock roll"); len(got.Tracks) != 1 || got.Tracks[0].FolderID == nil || *got.Tracks[0].FolderID != rock.ID {
		t.Errorf("after the move: %+v, want it in Rock", got.Tracks)
	}
	h.owner.do(http.MethodDelete, path, "")
	if got := h.owner.search("rock roll").titles(); len(got) != 0 {
		t.Errorf("after the delete: %v, want nothing", got)
	}

	h.owner.do(http.MethodPatch, fmt.Sprintf("/api/v1/folders/%d", rock.ID), `{"name":"Hard Rock"}`)
	if got := h.owner.search("hard").folderNames(); !slices.Equal(got, []string{"Hard Rock"}) {
		t.Errorf("after the rename: folders %v, want Hard Rock", got)
	}
	h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/folders/%d", rock.ID), "")
	if got := h.owner.search("hard").folderNames(); len(got) != 0 {
		t.Errorf("after the folder's delete: %v, want nothing", got)
	}
}

func TestSearchNeedsToViewTheLibrary(t *testing.T) {
	h := newHost(t)
	bob, _ := h.addUser("bob")
	if res := bob.do(http.MethodGet, "/api/v1/search?q=x", ""); res.Code != http.StatusForbidden {
		t.Errorf("search without view Library: status = %d, want 403", res.Code)
	}
}
