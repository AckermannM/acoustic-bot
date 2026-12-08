package server_test

import (
	"fmt"
	"net/http"
	"testing"
)

// contentsBody is a folder's contents as GET /library shows them.
type contentsBody struct {
	Folder    *folderBody     `json:"folder"`
	Ancestors []folderBody    `json:"ancestors"`
	Folders   []subfolderBody `json:"folders"`
	Tracks    []trackBody     `json:"tracks"`
	Stations  []stationBody   `json:"stations"`
}

type subfolderBody struct {
	folderBody
	DurationMs int64        `json:"durationMs"`
	CreatedBy  *userRefBody `json:"createdBy"`
}

type userRefBody struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// contents has c open a folder, or the top of the Library for 0.
func (c *client) contents(folder int64) contentsBody {
	c.t.Helper()
	target := "/api/v1/library"
	if folder != 0 {
		target += fmt.Sprintf("?folder=%d", folder)
	}
	res := c.do(http.MethodGet, target, "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("GET %s: status = %d, body %s", target, res.Code, res.Body)
	}
	return decodeAs[contentsBody](c.t, res)
}

func folderNames(fs []subfolderBody) []string {
	out := []string{}
	for _, f := range fs {
		out = append(out, f.Name)
	}
	return out
}

func trackTitles(ts []trackBody) []string {
	out := []string{}
	for _, t := range ts {
		out = append(out, t.Title)
	}
	return out
}

func TestTheTopOfTheLibraryListsItsFoldersThenItsTracksInNaturalOrder(t *testing.T) {
	h := newHost(t)
	h.owner.folder("Disc 10", 0)
	disc2 := h.owner.folder("disc 2", 0)
	h.owner.folder("Disc 1", 0)
	bonus := h.owner.folder("Bonus", disc2.ID)
	h.owner.upload(
		upload{"a.mp3", "tags:Track 10||"},
		upload{"b.mp3", "tags:track 2||"},
		upload{"c.mp3", "tags:Track 1||"},
	)
	// Every Track lasts 3 s: disc 2 holds one, and two more in Bonus.
	h.owner.uploadTo(disc2.ID, upload{"d.mp3", "in disc 2"})
	h.owner.uploadTo(bonus.ID, upload{"e.mp3", "bonus 1"}, upload{"f.mp3", "bonus 2"})

	got := h.owner.contents(0)
	if got.Folder != nil || len(got.Ancestors) != 0 {
		t.Errorf("folder = %+v, ancestors = %+v, want none at the top", got.Folder, got.Ancestors)
	}
	if names := fmt.Sprint(folderNames(got.Folders)); names != "[Disc 1 disc 2 Disc 10]" {
		t.Errorf("folders = %s, want [Disc 1 disc 2 Disc 10]", names)
	}
	if titles := fmt.Sprint(trackTitles(got.Tracks)); titles != "[Track 1 track 2 Track 10]" {
		t.Errorf("Tracks = %s, want [Track 1 track 2 Track 10]", titles)
	}
	for _, f := range got.Folders {
		want := map[string]int64{"Disc 1": 0, "disc 2": 9000, "Disc 10": 0}[f.Name]
		if f.DurationMs != want {
			t.Errorf("%s lasts %d ms, want %d", f.Name, f.DurationMs, want)
		}
	}
}

func TestAFolderListsItsAncestorsForTheBreadcrumb(t *testing.T) {
	h := newHost(t)
	rock := h.owner.folder("Rock", 0)
	indie := h.owner.folder("Indie", rock.ID)
	live := h.owner.folder("Live", indie.ID)
	h.owner.uploadTo(indie.ID, upload{"a.mp3", "tags:Song|Band|"})

	got := h.owner.contents(indie.ID)
	if got.Folder == nil || got.Folder.Name != "Indie" || parentOf(*got.Folder) != rock.ID {
		t.Errorf("folder = %+v, want Indie in Rock", got.Folder)
	}
	if len(got.Ancestors) != 1 || got.Ancestors[0].ID != rock.ID {
		t.Errorf("ancestors = %+v, want [Rock]", got.Ancestors)
	}
	if fmt.Sprint(folderNames(got.Folders)) != "[Live]" || fmt.Sprint(trackTitles(got.Tracks)) != "[Song]" {
		t.Errorf("contents = %v and %v, want [Live] and [Song]", folderNames(got.Folders), trackTitles(got.Tracks))
	}
	if deep := h.owner.contents(live.ID); len(deep.Ancestors) != 2 || deep.Ancestors[0].Name != "Rock" || deep.Ancestors[1].Name != "Indie" {
		t.Errorf("ancestors of Live = %+v, want [Rock Indie]", deep.Ancestors)
	}
}

func TestAMissingFolderHasNoContents(t *testing.T) {
	h := newHost(t)
	for _, q := range []string{"999", "0", "-1", "rock"} {
		if res := h.owner.do(http.MethodGet, "/api/v1/library?folder="+q, ""); res.Code != http.StatusNotFound {
			t.Errorf("folder=%s: status = %d, want 404 (body %s)", q, res.Code, res.Body)
		}
	}
}

func TestAFolderRecordsWhoCreatedItUntilTheyAreDeleted(t *testing.T) {
	h := newHost(t)
	curator, cu := h.addUser("carol")
	res := h.owner.do(http.MethodPost, "/api/v1/roles", mustJSON(map[string]any{
		"name": "Organiser", "permissions": []string{"library.folders"},
	}))
	if res.Code != http.StatusCreated {
		t.Fatalf("create Role: status = %d, body %s", res.Code, res.Body)
	}
	h.grant(toUser(h.role("Organiser"), cu))
	mine := curator.folder("Carol's", 0)
	h.owner.folder("The Owner's", 0)

	creator := func() *userRefBody {
		t.Helper()
		for _, f := range h.owner.contents(0).Folders {
			if f.ID == mine.ID {
				return f.CreatedBy
			}
		}
		t.Fatalf("folder %d isn't listed", mine.ID)
		return nil
	}
	if got := creator(); got == nil || got.ID != cu.ID || got.Username != "carol" {
		t.Errorf("creator = %+v, want carol", got)
	}
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/users/%d", cu.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete carol: status = %d, body %s", res.Code, res.Body)
	}
	if got := creator(); got != nil {
		t.Errorf("creator after carol is deleted = %+v, want none", got)
	}
}
