package server_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

type shareBody struct {
	User struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	} `json:"user"`
	MaxDownloads *int `json:"maxDownloads"`
	MaxMB        *int `json:"maxMB"`
}

type useBody struct {
	UserID *int64    `json:"userId"`
	Who    string    `json:"who"`
	URL    string    `json:"url"`
	At     time.Time `json:"at"`
	Bytes  int64     `json:"bytes"`
}

// pairOffline has c add an Egress named name and pairs it, without
// starting it.
func (c *client) pairOffline(name string) egressBody {
	c.t.Helper()
	token := c.addEgress(name)
	if res := c.do(http.MethodPost, "/api/v1/egress/pair", mustJSON(map[string]string{"token": token})); res.Code != http.StatusCreated {
		c.t.Fatalf("pair %s: status = %d", name, res.Code)
	}
	for _, e := range c.egresses() {
		if e.Name == name {
			return e
		}
	}
	c.t.Fatalf("%s isn't among the Egresses", name)
	return egressBody{}
}

func (c *client) shares(id int64) []shareBody {
	c.t.Helper()
	res := c.do(http.MethodGet, fmt.Sprintf("/api/v1/egresses/%d/shares", id), "")
	if res.Code != http.StatusOK {
		c.t.Fatalf("GET shares: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[[]shareBody](c.t, res)
}

func TestAnEgressOwnerSharesItWithUsersAndRevokesTheShare(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	h.addUser("carol")
	e := h.owner.pairOffline("Home")
	shares := fmt.Sprintf("/api/v1/egresses/%d/shares", e.ID)

	if res := h.owner.do(http.MethodPost, shares, `{"username":"bob","maxDownloads":5}`); res.Code != http.StatusCreated {
		t.Fatalf("share with bob: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPost, shares, `{"username":"bob","maxMB":100}`); res.Code != http.StatusOK {
		t.Fatalf("change bob's quota: status = %d, body %s", res.Code, res.Body)
	}
	got := h.owner.shares(e.ID)
	if len(got) != 1 || got[0].User.ID != bobUser.ID || got[0].MaxDownloads != nil || got[0].MaxMB == nil || *got[0].MaxMB != 100 {
		t.Errorf("shares = %+v, want bob's with 100 MB a day", got)
	}

	for body, want := range map[string]int{
		`{"username":"alice"}`:                   http.StatusBadRequest, // its owner
		`{"username":"nobody"}`:                  http.StatusNotFound,
		`{"username":"carol","maxDownloads":-1}`: http.StatusBadRequest,
		`{"role":"Curator"}`:                     http.StatusBadRequest,
	} {
		if res := h.owner.do(http.MethodPost, shares, body); res.Code != want {
			t.Errorf("share %s: status = %d, want %d", body, res.Code, want)
		}
	}
	if res := bob.do(http.MethodPost, shares, `{"username":"carol"}`); res.Code != http.StatusNotFound {
		t.Errorf("bob shares alice's: status = %d, want 404", res.Code)
	}

	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("%s/%d", shares, bobUser.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("revoke bob's share: status = %d, body %s", res.Code, res.Body)
	}
	if got := h.owner.shares(e.ID); len(got) != 0 {
		t.Errorf("shares after revoking = %+v, want none", got)
	}
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("%s/%d", shares, bobUser.ID), ""); res.Code != http.StatusNotFound {
		t.Errorf("revoke twice: status = %d, want 404", res.Code)
	}
	h.wantActivity(
		"alice egress.shared Home with bob",
		"alice egress.share_edited Home with bob",
		"alice egress.unshared Home with bob",
	)
}

func TestOwnersPauseAnyEgressButOnlyItsOwnerSharesIt(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	carol, _ := h.addUser("carol")
	h.grant(toUser(h.role("Admin"), bobUser))
	e := bob.pairOffline("Bob's")
	path := fmt.Sprintf("/api/v1/egresses/%d", e.ID)

	res := h.owner.do(http.MethodPatch, path, `{"paused":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("the Owner pauses bob's: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[egressBody](t, res); !got.Paused {
		t.Errorf("after pausing: %+v, want paused", got)
	}
	if res := carol.do(http.MethodPatch, path, `{"paused":false}`); res.Code != http.StatusNotFound {
		t.Errorf("carol resumes bob's: status = %d, want 404", res.Code)
	}
	if res := bob.do(http.MethodPatch, path, `{"paused":false}`); res.Code != http.StatusOK {
		t.Errorf("bob resumes his own: status = %d, want 200", res.Code)
	}
	if res := h.owner.do(http.MethodPost, path+"/shares", `{"username":"alice"}`); res.Code != http.StatusForbidden {
		t.Errorf("the Owner shares bob's with herself: status = %d, want 403", res.Code)
	}
	if res := h.owner.do(http.MethodGet, path+"/shares", ""); res.Code != http.StatusOK {
		t.Errorf("the Owner sees bob's shares: status = %d, want 200", res.Code)
	}
	if res := h.owner.do(http.MethodDelete, path, ""); res.Code != http.StatusNoContent {
		t.Errorf("the Owner removes bob's: status = %d, want 204", res.Code)
	}
	h.wantActivity(
		"bob egress.paired Bob's",
		"alice egress.paused Bob's",
		"bob egress.resumed Bob's",
		"alice egress.removed Bob's",
	)
}

func TestTheUsageLogShowsWhoFetchedWhatWhenAndHowMuch(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	e := h.owner.pairOffline("Home")
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	id, err := h.db.StartEgressUse(t.Context(), store.EgressUse{Egress: e.ID, User: bobUser.ID, URL: "https://youtu.be/song", At: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.FinishEgressUse(t.Context(), id, 4200); err != nil {
		t.Fatal(err)
	}

	uses := fmt.Sprintf("/api/v1/egresses/%d/uses", e.ID)
	res := h.owner.do(http.MethodGet, uses, "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET uses: status = %d, body %s", res.Code, res.Body)
	}
	got := decodeAs[[]useBody](t, res)
	if len(got) != 1 || got[0].UserID == nil || *got[0].UserID != bobUser.ID || got[0].Who != "bob" ||
		got[0].URL != "https://youtu.be/song" || !got[0].At.Equal(at) || got[0].Bytes != 4200 {
		t.Errorf("usage log = %+v, want bob's job", got)
	}
	if res := bob.do(http.MethodGet, uses, ""); res.Code != http.StatusNotFound {
		t.Errorf("bob reads alice's usage log: status = %d, want 404", res.Code)
	}
}
