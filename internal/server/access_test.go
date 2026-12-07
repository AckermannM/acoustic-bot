package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

type userBody struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Owner    bool   `json:"owner"`
}

type roleBody struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Shipped     bool     `json:"shipped"`
	Permissions []string `json:"permissions"`
}

type grantBody struct {
	ID      int64 `json:"id"`
	RoleID  int64 `json:"roleId"`
	Subject struct {
		Kind        string `json:"kind"`
		UserID      int64  `json:"userId"`
		VoiceServer string `json:"voiceServer"`
		ServerGroup int64  `json:"serverGroup"`
	} `json:"subject"`
	InstanceID *int64 `json:"instanceId"`
}

func decodeAs[T any](t *testing.T, res *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(res.Body).Decode(&v); err != nil {
		t.Fatalf("decode %s: %v", res.Body, err)
	}
	return v
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// addUser has the Owner create a User and returns them signed in.
func (h *host) addUser(name string) (*client, userBody) {
	h.t.Helper()
	res := h.owner.do(http.MethodPost, "/api/v1/users", credentials(name, "correct horse"))
	if res.Code != http.StatusCreated {
		h.t.Fatalf("create User %s: status = %d, body %s", name, res.Code, res.Body)
	}
	u := decodeAs[userBody](h.t, res)
	c := newClient(h.t, h.h)
	if res := c.do(http.MethodPost, "/api/v1/session", credentials(name, "correct horse")); res.Code != http.StatusOK {
		h.t.Fatalf("%s signs in: status = %d", name, res.Code)
	}
	return c, u
}

func (h *host) role(name string) roleBody {
	h.t.Helper()
	res := h.owner.do(http.MethodGet, "/api/v1/roles", "")
	if res.Code != http.StatusOK {
		h.t.Fatalf("GET /roles: status = %d", res.Code)
	}
	for _, r := range decodeAs[[]roleBody](h.t, res) {
		if r.Name == name {
			return r
		}
	}
	h.t.Fatalf("no Role %q", name)
	return roleBody{}
}

// grant has the Owner save a Grant and returns it.
func (h *host) grant(body map[string]any) grantBody {
	h.t.Helper()
	res := h.owner.do(http.MethodPost, "/api/v1/grants", mustJSON(body))
	if res.Code != http.StatusCreated {
		h.t.Fatalf("grant %v: status = %d, body %s", body, res.Code, res.Body)
	}
	return decodeAs[grantBody](h.t, res)
}

func toUser(role roleBody, u userBody) map[string]any {
	return map[string]any{"roleId": role.ID, "subject": map[string]any{"kind": "user", "userId": u.ID}}
}

func hostPermissions(t *testing.T, c *client) []string {
	t.Helper()
	res := c.do(http.MethodGet, "/api/v1/session", "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET /session: status = %d", res.Code)
	}
	return decodeSession(t, res).Permissions
}

func TestAUserManagerCreatesUsersWhoCanSignIn(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	if bobUser.Owner || bobUser.ID == 0 {
		t.Errorf("created User = %+v", bobUser)
	}
	if res := h.owner.do(http.MethodPost, "/api/v1/users", credentials("BOB", "correct horse")); res.Code != http.StatusConflict {
		t.Errorf("a second bob: status = %d, want 409", res.Code)
	}
	if res := h.owner.do(http.MethodPost, "/api/v1/users", credentials("carol", "short")); res.Code != http.StatusBadRequest {
		t.Errorf("a short password: status = %d, want 400", res.Code)
	}
	if res := bob.do(http.MethodPost, "/api/v1/users", credentials("carol", "correct horse")); res.Code != http.StatusForbidden {
		t.Errorf("bob without manage Users: status = %d, want 403", res.Code)
	}

	h.grant(toUser(h.role("Admin"), bobUser))
	if res := bob.do(http.MethodPost, "/api/v1/users", credentials("carol", "correct horse")); res.Code != http.StatusCreated {
		t.Errorf("bob as Admin: status = %d, want 201", res.Code)
	}
	res := bob.do(http.MethodGet, "/api/v1/users", "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET /users: status = %d", res.Code)
	}
	var names []string
	for _, u := range decodeAs[[]userBody](t, res) {
		names = append(names, u.Username)
	}
	if !slices.Equal(names, []string{"alice", "bob", "carol"}) {
		t.Errorf("Users = %v", names)
	}
}

func TestRolesAreCreatedEditedAndDeletedButShippedOnesStay(t *testing.T) {
	h := newHost(t)
	res := h.owner.do(http.MethodPost, "/api/v1/roles", `{"name":"Moderator","permissions":["queue.manage.any","playback.control"]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create Role: status = %d, body %s", res.Code, res.Body)
	}
	mod := decodeAs[roleBody](t, res)
	if mod.Shipped || !slices.Equal(mod.Permissions, []string{"playback.control", "queue.manage.any"}) {
		t.Errorf("created Role = %+v", mod)
	}

	for name, body := range map[string]string{
		"unknown Permission": `{"name":"X","permissions":["fly"]}`,
		"no name":            `{"name":" ","permissions":[]}`,
	} {
		if res := h.owner.do(http.MethodPost, "/api/v1/roles", body); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, res.Code)
		}
	}
	if res := h.owner.do(http.MethodPost, "/api/v1/roles", `{"name":"curator","permissions":[]}`); res.Code != http.StatusConflict {
		t.Errorf("a second Curator: status = %d, want 409", res.Code)
	}

	path := fmt.Sprintf("/api/v1/roles/%d", mod.ID)
	res = h.owner.do(http.MethodPatch, path, `{"name":"Mod","permissions":["queue.add"]}`)
	if res.Code != http.StatusOK {
		t.Fatalf("edit Role: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[roleBody](t, res); got.Name != "Mod" || !slices.Equal(got.Permissions, []string{"queue.add"}) {
		t.Errorf("edited Role = %+v", got)
	}
	if res := h.owner.do(http.MethodDelete, path, ""); res.Code != http.StatusNoContent {
		t.Errorf("delete Role: status = %d", res.Code)
	}

	curator := h.role("Curator")
	curatorPath := fmt.Sprintf("/api/v1/roles/%d", curator.ID)
	if !curator.Shipped {
		t.Error("Curator isn't marked shipped")
	}
	if res := h.owner.do(http.MethodPatch, curatorPath, `{"name":"Curator","permissions":["library.view"]}`); res.Code != http.StatusOK {
		t.Errorf("edit Curator: status = %d", res.Code)
	}
	if res := h.owner.do(http.MethodDelete, curatorPath, ""); res.Code != http.StatusConflict {
		t.Errorf("delete Curator: status = %d, want 409", res.Code)
	}

	bob, _ := h.addUser("bob")
	if res := bob.do(http.MethodPost, "/api/v1/roles", `{"name":"Mine","permissions":[]}`); res.Code != http.StatusForbidden {
		t.Errorf("bob without manage Roles: status = %d, want 403", res.Code)
	}
}

func TestAHostWideGrantGivesAUserTheRolesPermissions(t *testing.T) {
	h := newHost(t)
	bob, bobUser := h.addUser("bob")
	if got := hostPermissions(t, bob); len(got) != 0 {
		t.Fatalf("bob without Grants holds %v", got)
	}

	g := h.grant(toUser(h.role("Listener"), bobUser))
	want := []string{"library.view", "links.stream", "queue.add", "queue.manage.own", "sounds.play", "companion.authorise"}
	if got := hostPermissions(t, bob); !slices.Equal(got, want) {
		t.Errorf("bob as Listener holds %v, want %v", got, want)
	}
	if res := bob.do(http.MethodGet, "/api/v1/tracks", ""); res.Code != http.StatusOK {
		t.Errorf("bob lists Tracks: status = %d", res.Code)
	}

	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/grants/%d", g.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete Grant: status = %d", res.Code)
	}
	if res := bob.do(http.MethodGet, "/api/v1/tracks", ""); res.Code != http.StatusForbidden {
		t.Errorf("bob lists Tracks after the Grant went: status = %d, want 403", res.Code)
	}
}

func TestAnInstanceGrantConfersOnlyInstanceLevelPermissionsThere(t *testing.T) {
	h := newHost(t)
	lounge := h.create(loungeJSON)
	other := h.create(`{"name":"Other","nickname":"Other Bot","serverAddress":"ts.example.org"}`)
	bob, bobUser := h.addUser("bob")

	g := toUser(h.role("Admin"), bobUser)
	g["instanceId"] = lounge.ID
	h.grant(g)

	if got := hostPermissions(t, bob); len(got) != 0 {
		t.Errorf("an Instance Grant gave bob Host Permissions %v", got)
	}
	res := bob.do(http.MethodGet, "/api/v1/instances", "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET /instances: status = %d", res.Code)
	}
	perms := map[int64][]string{}
	for _, in := range decodeAs[[]struct {
		ID          int64    `json:"id"`
		Permissions []string `json:"permissions"`
	}](t, res) {
		perms[in.ID] = in.Permissions
	}
	want := []string{"links.stream", "playback.control", "queue.add", "queue.add_front", "queue.manage.own",
		"queue.manage.any", "sounds.play", "instance.connect", "instance.settings"}
	if !slices.Equal(perms[lounge.ID], want) {
		t.Errorf("bob's Permissions on the Lounge = %v, want %v", perms[lounge.ID], want)
	}
	if len(perms[other.ID]) != 0 {
		t.Errorf("bob's Permissions on the other Instance = %v, want none", perms[other.ID])
	}

	if res := bob.do(http.MethodPatch, fmt.Sprintf("/api/v1/instances/%d", lounge.ID), `{"nickname":"Bob's Bot"}`); res.Code != http.StatusOK {
		t.Errorf("bob edits the Lounge: status = %d, body %s", res.Code, res.Body)
	}
	if res := bob.do(http.MethodPatch, fmt.Sprintf("/api/v1/instances/%d", other.ID), `{"nickname":"Bob's Bot"}`); res.Code != http.StatusForbidden {
		t.Errorf("bob edits the other Instance: status = %d, want 403", res.Code)
	}
	if res := bob.do(http.MethodDelete, fmt.Sprintf("/api/v1/instances/%d", lounge.ID), ""); res.Code != http.StatusForbidden {
		t.Errorf("bob deletes the Lounge: status = %d, want 403", res.Code)
	}
	if res := bob.do(http.MethodPatch, "/api/v1/instances/999", `{"nickname":"Bob's Bot"}`); res.Code != http.StatusForbidden {
		t.Errorf("bob edits an unknown Instance: status = %d, want 403", res.Code)
	}
}

func TestAServerGroupGrantNamesAVoiceServer(t *testing.T) {
	h := newHost(t)
	lounge := h.create(loungeJSON)
	curator := h.role("Curator")
	for name, body := range map[string]map[string]any{
		"no Voice server": {"roleId": curator.ID, "subject": map[string]any{"kind": "serverGroup", "serverGroup": 7}},
		"another Voice server than the Instance's": {"roleId": curator.ID, "instanceId": lounge.ID,
			"subject": map[string]any{"kind": "serverGroup", "serverGroup": 7, "voiceServer": "other.example.org"}},
		"unknown subject": {"roleId": curator.ID, "subject": map[string]any{"kind": "everyone"}},
	} {
		if res := h.owner.do(http.MethodPost, "/api/v1/grants", mustJSON(body)); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400, body %s", name, res.Code, res.Body)
		}
	}
	g := h.grant(map[string]any{"roleId": curator.ID, "instanceId": lounge.ID,
		"subject": map[string]any{"kind": "serverGroup", "serverGroup": 7, "voiceServer": "TS.example.org:9987"}})
	if g.Subject.VoiceServer != "ts.example.org:9987" || g.Subject.ServerGroup != 7 || g.InstanceID == nil || *g.InstanceID != lounge.ID {
		t.Errorf("saved Grant = %+v", g)
	}

	res := h.owner.do(http.MethodGet, "/api/v1/grants", "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET /grants: status = %d", res.Code)
	}
	grants := decodeAs[[]grantBody](t, res)
	// The Guests' Host-wide Guest Role, and the new one.
	if len(grants) != 2 || grants[0].Subject.Kind != "guests" || grants[0].InstanceID != nil {
		t.Errorf("Grants = %+v", grants)
	}

	bob, _ := h.addUser("bob")
	if res := bob.do(http.MethodPost, "/api/v1/grants", mustJSON(map[string]any{"roleId": curator.ID, "subject": map[string]any{"kind": "guests"}})); res.Code != http.StatusForbidden {
		t.Errorf("bob without manage Roles & Grants: status = %d, want 403", res.Code)
	}
}

func TestTheLastOwnerCantBeRemovedOrDemoted(t *testing.T) {
	h := newHost(t)
	alice := decodeSession(t, h.owner.do(http.MethodGet, "/api/v1/session", "")).User
	alicePath := fmt.Sprintf("/api/v1/users/%d", alice.ID)

	if res := h.owner.do(http.MethodDelete, alicePath, ""); res.Code != http.StatusConflict {
		t.Errorf("delete the last Owner: status = %d, want 409", res.Code)
	}
	if res := h.owner.do(http.MethodPatch, alicePath, `{"owner":false}`); res.Code != http.StatusConflict {
		t.Errorf("demote the last Owner: status = %d, want 409", res.Code)
	}

	// An Admin manages Users but can't make, unmake or remove Owners.
	bob, bobUser := h.addUser("bob")
	h.grant(toUser(h.role("Admin"), bobUser))
	bobPath := fmt.Sprintf("/api/v1/users/%d", bobUser.ID)
	if res := bob.do(http.MethodPatch, bobPath, `{"owner":true}`); res.Code != http.StatusForbidden {
		t.Errorf("an Admin makes themself an Owner: status = %d, want 403", res.Code)
	}
	if res := bob.do(http.MethodDelete, alicePath, ""); res.Code != http.StatusForbidden {
		t.Errorf("an Admin deletes an Owner: status = %d, want 403", res.Code)
	}

	res := h.owner.do(http.MethodPatch, bobPath, `{"owner":true}`)
	if res.Code != http.StatusOK || !decodeAs[userBody](t, res).Owner {
		t.Fatalf("make bob an Owner: status = %d", res.Code)
	}
	if res := h.owner.do(http.MethodPatch, alicePath, `{"owner":false}`); res.Code != http.StatusOK {
		t.Errorf("demote one of two Owners: status = %d", res.Code)
	}
	if res := bob.do(http.MethodDelete, alicePath, ""); res.Code != http.StatusNoContent {
		t.Errorf("delete a former Owner: status = %d", res.Code)
	}
	if res := h.owner.do(http.MethodGet, "/api/v1/session", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("a deleted User's session still works: status = %d", res.Code)
	}
}
