package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/activity"
)

type activityBody struct {
	ID       int64  `json:"id"`
	At       string `json:"at"`
	UserID   *int64 `json:"userId"`
	Actor    string `json:"actor"`
	Action   string `json:"action"`
	Subject  string `json:"subject"`
	Instance string `json:"instance"`
}

type activityPage struct {
	Entries       []activityBody `json:"entries"`
	RetentionDays int            `json:"retentionDays"`
}

// activity returns the activity log, newest first, as the Owner reads it.
func (h *host) activity() []activityBody {
	h.t.Helper()
	res := h.owner.do(http.MethodGet, "/api/v1/activity", "")
	if res.Code != http.StatusOK {
		h.t.Fatalf("GET /activity: status = %d, body %s", res.Code, res.Body)
	}
	return decodeAs[activityPage](h.t, res).Entries
}

// line is an entry as one line: "actor action subject @instance".
func (e activityBody) line() string {
	s := e.Actor + " " + e.Action
	if e.Subject != "" {
		s += " " + e.Subject
	}
	if e.Instance != "" {
		s += " @" + e.Instance
	}
	return s
}

// lines returns the activity log's entries as lines, oldest first.
func (h *host) activityLines() []string {
	h.t.Helper()
	out := []string{}
	for _, e := range slices.Backward(h.activity()) {
		out = append(out, e.line())
	}
	return out
}

// wantActivity checks that the activity log ends with want, oldest first.
func (h *host) wantActivity(want ...string) {
	h.t.Helper()
	got := h.activityLines()
	if len(got) < len(want) || !slices.Equal(got[len(got)-len(want):], want) {
		h.t.Errorf("activity log =\n  %s\nwant it to end with\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestSignInsAreLogged(t *testing.T) {
	h := newHost(t)
	_, bob := h.addUser("bob")
	if res := newClient(t, h.h).do(http.MethodPost, "/api/v1/session", credentials("bob", "wrong password")); res.Code != http.StatusUnauthorized {
		t.Fatalf("a wrong password: status = %d", res.Code)
	}
	h.wantActivity("bob session.signed_in")
	if e := h.activity()[0]; e.UserID == nil || *e.UserID != bob.ID || e.At == "" {
		t.Errorf("entry = %+v, want bob's User ID and a time", e)
	}
}

func TestLibraryChangesAreLogged(t *testing.T) {
	h := newHost(t)
	created := func(target, body string) int64 {
		t.Helper()
		res := h.owner.do(http.MethodPost, target, body)
		if res.Code != http.StatusCreated {
			t.Fatalf("POST %s: status = %d, body %s", target, res.Code, res.Body)
		}
		return decodeAs[struct{ ID int64 }](t, res).ID
	}
	_, tracks, _ := h.owner.upload(upload{"a.mp3", "tags:Song|Band|"}, upload{"b.mp3", "music B"})
	h.owner.upload(upload{"b.mp3", "music B"}) // a duplicate adds nothing
	song, b := tracks[0].ID, tracks[1].ID
	h.mustDo(http.MethodPatch, fmt.Sprintf("/api/v1/tracks/%d", song), `{"title":"Hit"}`)
	rock := created("/api/v1/folders", `{"name":"Rock"}`)
	h.mustDo(http.MethodPatch, fmt.Sprintf("/api/v1/folders/%d", rock), `{"name":"Stone"}`)
	h.mustDo(http.MethodPost, "/api/v1/library/move", fmt.Sprintf(`{"trackIds":[%d,%d],"target":%d}`, song, b, rock))
	mix := created("/api/v1/playlists", fmt.Sprintf(`{"name":"Mix","trackIds":[%d]}`, song))
	h.mustDo(http.MethodPatch, fmt.Sprintf("/api/v1/playlists/%d", mix), `{"name":"Mixtape"}`)
	h.mustDo(http.MethodPost, fmt.Sprintf("/api/v1/playlists/%d/tracks", mix), fmt.Sprintf(`{"trackIds":[%d]}`, b))
	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/playlists/%d", mix), "")
	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/tracks/%d", b), "")
	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/folders/%d", rock), "")
	old := created("/api/v1/folders", `{"name":"Old"}`)
	_, tracks, _ = h.owner.upload(upload{"c.mp3", "music C"})
	h.mustDo(http.MethodPost, "/api/v1/library/delete", fmt.Sprintf(`{"folderIds":[%d],"trackIds":[%d],"dryRun":true}`, old, tracks[0].ID))
	h.mustDo(http.MethodPost, "/api/v1/library/delete", fmt.Sprintf(`{"folderIds":[%d],"trackIds":[%d]}`, old, tracks[0].ID))

	h.wantActivity(
		"alice track.added Band – Song",
		"alice track.added b",
		"alice track.edited Band – Hit",
		"alice folder.created Rock",
		"alice folder.edited Stone",
		"alice library.moved Band – Hit, b to Stone",
		"alice playlist.created Mix",
		"alice playlist.edited Mixtape",
		"alice playlist.edited Mixtape",
		"alice playlist.deleted Mixtape",
		"alice track.deleted b",
		"alice folder.deleted Stone (1 folder, 1 Track)",
		"alice folder.created Old",
		"alice track.added c",
		"alice library.deleted Old, c (1 folder, 1 Track)",
	)
}

func TestStationChangesAreLogged(t *testing.T) {
	h := newHost(t)
	res := h.owner.do(http.MethodPost, "/api/v1/stations", `{"name":"Radio","url":"https://radio.example/stream"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("add a Station: status = %d, body %s", res.Code, res.Body)
	}
	id := decodeAs[struct{ ID int64 }](t, res).ID
	h.mustDo(http.MethodPatch, fmt.Sprintf("/api/v1/stations/%d", id), `{"name":"Jazz FM"}`)
	h.mustDo(http.MethodPost, "/api/v1/library/delete", fmt.Sprintf(`{"stationIds":[%d],"dryRun":true}`, id))
	h.mustDo(http.MethodDelete, fmt.Sprintf("/api/v1/stations/%d", id), "")

	h.wantActivity(
		"alice station.added Radio",
		"alice station.edited Jazz FM",
		"alice station.deleted Jazz FM",
	)
}

func TestQueueSkipsAndRemovalsAreLogged(t *testing.T) {
	h := newHost(t)
	id, base, tr := h.connectedWithTracks("A", "B", "C", "D")
	for _, n := range []string{"A", "B", "C", "D"} {
		h.mustDo(http.MethodPost, base+"/queue", trackJSON(tr[n]))
	}
	h.mustDo(http.MethodPost, base+"/next", "")
	q := h.queue(id)
	if titles(q) != "C,D" {
		t.Fatalf("queue = %s, want C,D", titles(q))
	}
	h.mustDo(http.MethodDelete, fmt.Sprintf("%s/queue/%d", base, q[1].ID), "")
	h.mustDo(http.MethodDelete, base+"/queue", "")

	h.wantActivity(
		"alice queue.skipped A @Lounge",
		"alice queue.removed D @Lounge",
		"alice queue.cleared 1 item @Lounge",
	)
}

func TestRoleGrantAndOwnerChangesAreLogged(t *testing.T) {
	h := newHost(t)
	_, bob := h.addUser("bob")
	in := h.create(loungeJSON)

	res := h.owner.do(http.MethodPost, "/api/v1/roles", `{"name":"Usher","permissions":["users.manage"]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create Role: status = %d", res.Code)
	}
	role := decodeAs[roleBody](t, res)
	if res := h.owner.do(http.MethodPatch, fmt.Sprintf("/api/v1/roles/%d", role.ID), `{"name":"Doorman","permissions":[]}`); res.Code != http.StatusOK {
		t.Fatalf("edit Role: status = %d", res.Code)
	}
	toBob := h.grant(toUser(role, bob))
	toGroup := h.grant(map[string]any{"roleId": role.ID, "instanceId": in.ID,
		"subject": map[string]any{"kind": "serverGroup", "voiceServer": "ts.example.org", "serverGroup": 7}})
	toGuests := h.grant(map[string]any{"roleId": role.ID, "subject": map[string]any{"kind": "guests"}})
	for _, g := range []grantBody{toBob, toGroup, toGuests} {
		if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/grants/%d", g.ID), ""); res.Code != http.StatusNoContent {
			t.Fatalf("delete Grant: status = %d", res.Code)
		}
	}
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/roles/%d", role.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete Role: status = %d", res.Code)
	}
	for _, owner := range []string{"true", "false"} {
		if res := h.owner.do(http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", bob.ID), `{"owner":`+owner+`}`); res.Code != http.StatusOK {
			t.Fatalf("owner %s: status = %d", owner, res.Code)
		}
	}

	h.wantActivity(
		"alice role.created Usher",
		"alice role.edited Doorman",
		"alice grant.created Doorman to bob",
		"alice grant.created Doorman to server group 7 on ts.example.org:9987 @Lounge",
		"alice grant.created Doorman to the Guests",
		"alice grant.deleted Doorman to bob",
		"alice grant.deleted Doorman to server group 7 on ts.example.org:9987 @Lounge",
		"alice grant.deleted Doorman to the Guests",
		"alice role.deleted Doorman",
		"alice user.made_owner bob",
		"alice user.unmade_owner bob",
	)
}

func TestTheActivityLogNeedsManageUsers(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	if res := bob.do(http.MethodGet, "/api/v1/activity", ""); res.Code != http.StatusForbidden {
		t.Errorf("bob without manage Users: status = %d, want 403", res.Code)
	}
	res := h.owner.do(http.MethodPost, "/api/v1/roles", `{"name":"Usher","permissions":["users.manage"]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create Role: status = %d", res.Code)
	}
	h.grant(toUser(decodeAs[roleBody](t, res), bobUser))
	res = bob.do(http.MethodGet, "/api/v1/activity", "")
	if res.Code != http.StatusOK {
		t.Fatalf("bob with manage Users: status = %d, want 200", res.Code)
	}
	if page := decodeAs[activityPage](t, res); len(page.Entries) == 0 || page.RetentionDays != 30 {
		t.Errorf("activity = %+v, want entries kept 30 days", page)
	}
}

func TestHostSettingsSetHowLongEntriesAreKept(t *testing.T) {
	h := newHost(t)
	old := activity.Entry{At: time.Now().Add(-10 * 24 * time.Hour), Actor: "zed", Action: activity.SignedIn}
	if err := h.db.RecordActivity(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	bob, bobUser := h.addUser("bob")
	res := h.owner.do(http.MethodPost, "/api/v1/roles", `{"name":"Usher","permissions":["users.manage"]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create Role: status = %d", res.Code)
	}
	h.grant(toUser(decodeAs[roleBody](t, res), bobUser))
	if res := bob.do(http.MethodPut, "/api/v1/settings/activity", `{"retentionDays":7}`); res.Code != http.StatusForbidden {
		t.Errorf("bob without Host settings: status = %d, want 403", res.Code)
	}
	for _, body := range []string{`{"retentionDays":0}`, `{"retentionDays":3651}`, `{"retentionDays":"7"}`} {
		if res := h.owner.do(http.MethodPut, "/api/v1/settings/activity", body); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", body, res.Code)
		}
	}
	before := h.activityLines()
	if len(before) == 0 || before[0] != "zed session.signed_in" {
		t.Fatalf("activity log = %v, want zed's 10-day-old entry first", before)
	}

	res = h.owner.do(http.MethodPut, "/api/v1/settings/activity", `{"retentionDays":7}`)
	if res.Code != http.StatusOK {
		t.Fatalf("retention of 7 days: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[struct{ RetentionDays int }](t, res); got.RetentionDays != 7 {
		t.Errorf("answer = %+v, want 7 days", got)
	}
	if got := h.activityLines(); !slices.Equal(got, before[1:]) {
		t.Errorf("activity log = %v, want %v: zed's 10-day-old entry gone", got, before[1:])
	}
}

func TestTheActivityLogIsReadInPages(t *testing.T) {
	h := newHost(t)
	h.addUser("bob")
	h.addUser("carol")
	h.addUser("dave")
	page := func(query string) []activityBody {
		t.Helper()
		res := h.owner.do(http.MethodGet, "/api/v1/activity?"+query, "")
		if res.Code != http.StatusOK {
			t.Fatalf("GET /activity?%s: status = %d", query, res.Code)
		}
		return decodeAs[activityPage](t, res).Entries
	}
	first := page("limit=2")
	if len(first) != 2 || first[0].Actor != "dave" || first[1].Actor != "carol" {
		t.Fatalf("first page = %+v, want dave's and carol's sign-ins", first)
	}
	if next := page(fmt.Sprintf("limit=2&before=%d", first[1].ID)); len(next) != 1 || next[0].Actor != "bob" {
		t.Errorf("next page = %+v, want bob's sign-in", next)
	}
	for _, q := range []string{"before=soon", "limit=0", "limit=101"} {
		if res := h.owner.do(http.MethodGet, "/api/v1/activity?"+q, ""); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", q, res.Code)
		}
	}
}
