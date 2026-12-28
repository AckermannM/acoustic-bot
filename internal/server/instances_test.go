package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio/audiotest"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/password"
	"github.com/AckermannM/acoustic-bot/internal/server"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

type instanceBody struct {
	Platform           string `json:"platform"`
	CommunityID        string `json:"communityId"`
	ID                 int64  `json:"id"`
	Name               string `json:"name"`
	Nickname           string `json:"nickname"`
	ServerAddress      string `json:"serverAddress"`
	HasServerPassword  bool   `json:"hasServerPassword"`
	Channel            string `json:"channel"`
	ChannelID          string `json:"channelId"`
	HasChannelPassword bool   `json:"hasChannelPassword"`
	Identity           string `json:"identity"`
	Connected          bool   `json:"connected"`
	Status             struct {
		State   string         `json:"state"`
		Channel *voice.Channel `json:"channel"`
		Error   string         `json:"error"`
		Playing *struct {
			ID      int64  `json:"id"`
			Title   string `json:"title"`
			Station bool   `json:"station"`
		} `json:"playing"`
		Sound *struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"sound"`
	} `json:"status"`
	Volume        int    `json:"volume"`
	CommandPrefix string `json:"commandPrefix"`
}

// host is a signed-in Owner on a Host whose Voice server is a fake.
type host struct {
	t  *testing.T
	db *store.Store
	// platform is its fake TeamSpeak 3, and platforms all it has.
	platform  *voicetest.Platform
	platforms voice.Platforms
	h         http.Handler
	owner     *client
	// blobs is the blob store's directory.
	blobs string
	o     server.Options
	m     *instance.Manager
	// decode is how its Instances decode Tracks; nil means a long tone.
	decode decodeFunc
	// clock is the Host's time, which moves only when a test moves it.
	clock *testClock
}

// decodeFunc is an instance.Options.Decode.
type decodeFunc func(path string, from time.Duration) (io.ReadCloser, error)

func newHost(t *testing.T) *host {
	t.Helper()
	return newHostDecoding(t, nil)
}

// newHostDecoding is newHost whose Instances decode every Track with
// decode; nil means a long tone.
func newHostDecoding(t *testing.T, decode decodeFunc) *host {
	t.Helper()
	db := openStore(t)
	p := &voicetest.Platform{Channels: []voice.Channel{
		{ID: "1", Name: "Spacer", Path: "Spacer"},
		{ID: "2", Name: "Music", Path: "Music"},
		{ID: "3", ParentID: "2", Name: "Lounge", Path: "Music/Lounge"},
	}}
	h := startHost(t, db, p, options(t, db), decode)
	if res := h.owner.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	return h
}

// startHost runs a Host on db with o, its Instances on p, as TeamSpeak 3,
// decoding Tracks with decode, or as a long tone for nil.
func startHost(t *testing.T, db *store.Store, p *voicetest.Platform, o server.Options, decode decodeFunc) *host {
	t.Helper()
	h := startHostOn(t, db, voice.Platforms{voice.TeamSpeak3: p}, o, decode)
	h.platform = p
	return h
}

// startHostOn is startHost with these Voice platforms.
func startHostOn(t *testing.T, db *store.Store, ps voice.Platforms, o server.Options, decode decodeFunc) *host {
	t.Helper()
	dec := decode
	if dec == nil {
		dec = func(string, time.Duration) (io.ReadCloser, error) { return audiotest.Tone(5000, 1000), nil }
	}
	m := instance.NewManager(instance.Options{
		Platforms:  ps,
		Store:      db,
		NewEncoder: audiotest.NewEncoderFunc(),
		Decode:     dec,
		Stream:     func(string) (io.ReadCloser, error) { return audiotest.Tone(5000, 1000), nil },
		OpenStream: func(context.Context, instance.Track, time.Duration) (io.ReadCloser, error) {
			return audiotest.Tone(5000, 1000), nil
		},
		Fallback:     instance.Library{Store: db, TrackPath: o.Blobs.Path}.Fallback,
		AwaitPending: o.Jobs.AwaitPending,
	})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	o.Instances = m
	var clock *testClock
	if o.Now == nil {
		clock = &testClock{now: time.Now()}
		o.Now = clock.Now
	}
	h := server.New(o)
	return &host{t: t, db: db, platforms: ps, h: h, owner: newClient(t, h), blobs: o.Blobs.Dir(), o: o, m: m, decode: decode, clock: clock}
}

// restarted stops the Host's Instances and returns the same Host started
// afresh, its Owner signed in again.
func (h *host) restarted() *host {
	h.t.Helper()
	return h.restartedWith(h.platforms)
}

// restartedWith is restarted on these Voice platforms.
func (h *host) restartedWith(ps voice.Platforms) *host {
	h.t.Helper()
	h.m.Shutdown(h.t.Context())
	h2 := startHostOn(h.t, h.db, ps, h.o, h.decode)
	h2.platform = h.platform
	h2.owner.cookie = h.owner.cookie
	h2.clock = h.clock
	return h2
}

const loungeJSON = `{"name":"Lounge","nickname":"Lounge Bot","serverAddress":"ts.example.org",
	"serverPassword":"server-secret","channel":"Music","channelPassword":"channel-secret"}`

func decodeInstance(t *testing.T, res *httptest.ResponseRecorder) instanceBody {
	t.Helper()
	var b instanceBody
	if err := json.NewDecoder(res.Body).Decode(&b); err != nil {
		t.Fatal(err)
	}
	return b
}

func (h *host) create(body string) instanceBody {
	h.t.Helper()
	res := h.owner.do(http.MethodPost, "/api/v1/instances", body)
	if res.Code != http.StatusCreated {
		h.t.Fatalf("create: status = %d, body %s", res.Code, res.Body)
	}
	return decodeInstance(h.t, res)
}

func (h *host) get(id int64) instanceBody {
	h.t.Helper()
	res := h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/instances/%d", id), "")
	if res.Code != http.StatusOK {
		h.t.Fatalf("get: status = %d, body %s", res.Code, res.Body)
	}
	return decodeInstance(h.t, res)
}

// waitFor polls the Instance until its state is want.
func (h *host) waitFor(id int64, want string) instanceBody {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		in := h.get(id)
		if in.Status.State == want {
			return in
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("Instance %d: state = %q, want %q", id, in.Status.State, want)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestCreatingAnInstanceGivesItAFreshIdentityKeptSecret(t *testing.T) {
	h := newHost(t)

	res := h.owner.do(http.MethodPost, "/api/v1/instances", loungeJSON)
	if res.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", res.Code, res.Body)
	}
	raw := res.Body.String()
	in := decodeInstance(t, res)
	if in.ID == 0 || in.Name != "Lounge" || in.Nickname != "Lounge Bot" || in.ServerAddress != "ts.example.org" ||
		in.Channel != "Music" || !in.HasServerPassword || !in.HasChannelPassword || in.Connected ||
		in.Status.State != "disconnected" {
		t.Errorf("created = %+v", in)
	}
	if in.Identity != "uid-1" {
		t.Errorf("identity = %q, want the public UID uid-1", in.Identity)
	}
	stored, err := h.db.Instance(t.Context(), in.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Identity.Secret != "secret-1" {
		t.Errorf("stored identity = %q, want the freshly generated secret-1", stored.Identity.Secret)
	}
	second := h.create(strings.Replace(loungeJSON, "Lounge", "Gaming", 1))
	if second.Identity == in.Identity {
		t.Errorf("two Instances share identity %q", in.Identity)
	}

	list := h.owner.do(http.MethodGet, "/api/v1/instances", "")
	if list.Code != http.StatusOK {
		t.Fatalf("list: status = %d", list.Code)
	}
	for _, body := range []string{raw, list.Body.String()} {
		for _, secret := range []string{"secret-1", "server-secret", "channel-secret"} {
			if strings.Contains(body, secret) {
				t.Errorf("response leaks %q: %s", secret, body)
			}
		}
	}
	var all []instanceBody
	if err := json.Unmarshal(list.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Name != "Lounge" || all[1].Name != "Gaming" {
		t.Errorf("list = %+v", all)
	}
}

func TestInstanceSettingsAreValidated(t *testing.T) {
	h := newHost(t)
	cases := map[string]string{
		"not JSON":                `nope`,
		"no name":                 `{"nickname":"Lounge Bot","serverAddress":"ts.example.org"}`,
		"blank name":              `{"name":"  ","nickname":"Lounge Bot","serverAddress":"ts.example.org"}`,
		"short nickname":          `{"name":"Lounge","nickname":"DJ","serverAddress":"ts.example.org"}`,
		"long nickname":           `{"name":"Lounge","nickname":"` + strings.Repeat("x", 31) + `","serverAddress":"ts.example.org"}`,
		"no address":              `{"name":"Lounge","nickname":"Lounge Bot"}`,
		"spaces in address":       `{"name":"Lounge","nickname":"Lounge Bot","serverAddress":"ts example org"}`,
		"channel ID not a number": `{"name":"Lounge","nickname":"Lounge Bot","serverAddress":"ts.example.org","channelId":"Music"}`,
		"channel path and ID":     `{"name":"Lounge","nickname":"Lounge Bot","serverAddress":"ts.example.org","channel":"Music","channelId":"2"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if res := h.owner.do(http.MethodPost, "/api/v1/instances", body); res.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", res.Code)
			}
		})
	}
	if all, _ := h.db.Instances(t.Context()); len(all) != 0 {
		t.Errorf("refused creates made %d Instances", len(all))
	}
}

func TestEditingSettingsKeepsPasswordsLeftOut(t *testing.T) {
	h := newHost(t)
	in := h.create(loungeJSON)
	target := fmt.Sprintf("/api/v1/instances/%d", in.ID)

	res := h.owner.do(http.MethodPatch, target, `{"nickname":"Renamed Bot","channelPassword":""}`)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", res.Code, res.Body)
	}
	got := decodeInstance(t, res)
	if got.Nickname != "Renamed Bot" || got.Name != "Lounge" || !got.HasServerPassword || got.HasChannelPassword {
		t.Errorf("after edit = %+v", got)
	}
	stored, _ := h.db.Instance(t.Context(), in.ID)
	if stored.Settings.ServerPassword != "server-secret" || stored.Settings.ChannelPassword != "" {
		t.Errorf("stored settings = %+v", stored.Settings)
	}
	if res := h.owner.do(http.MethodPatch, target, `{"nickname":"x"}`); res.Code != http.StatusBadRequest {
		t.Errorf("invalid edit: status = %d, want 400", res.Code)
	}
	if res := h.owner.do(http.MethodPatch, "/api/v1/instances/999", `{"nickname":"Renamed Bot"}`); res.Code != http.StatusNotFound {
		t.Errorf("editing a missing Instance: status = %d, want 404", res.Code)
	}
}

func TestConnectMoveAndDisconnectFromTheAPI(t *testing.T) {
	h := newHost(t)
	in := h.create(loungeJSON)
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)

	if res := h.owner.do(http.MethodGet, base+"/channels", ""); res.Code != http.StatusConflict {
		t.Errorf("channels while disconnected: status = %d, want 409", res.Code)
	}
	if res := h.owner.do(http.MethodPost, base+"/connect", ""); res.Code != http.StatusAccepted {
		t.Fatalf("connect: status = %d, body %s", res.Code, res.Body)
	}
	got := h.waitFor(in.ID, "connected")
	if !got.Connected || got.Status.Channel == nil || got.Status.Channel.Path != "Music" {
		t.Errorf("after connect = %+v", got)
	}
	want := voice.Config{
		Platform: voice.TeamSpeak3,
		Identity: "secret-1", Address: "ts.example.org", ServerPassword: "server-secret",
		Nickname: "Lounge Bot", Channel: "Music", ChannelPassword: "channel-secret",
	}
	if a := h.platform.Attempts(); len(a) != 1 || a[0].Config != want {
		t.Errorf("attempts = %+v, want one with %+v", a, want)
	}

	res := h.owner.do(http.MethodGet, base+"/channels", "")
	var chs []voice.Channel
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &chs) != nil || len(chs) != 3 {
		t.Fatalf("channels: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPost, base+"/move", `{"channelId":"3"}`); res.Code != http.StatusOK {
		t.Fatalf("move: status = %d, body %s", res.Code, res.Body)
	}
	if got := h.get(in.ID); got.Status.Channel == nil || got.Status.Channel.Path != "Music/Lounge" {
		t.Errorf("after move = %+v", got.Status)
	}
	if res := h.owner.do(http.MethodPost, base+"/move", `{"channelId":"99"}`); res.Code != http.StatusBadRequest {
		t.Errorf("move to a missing channel: status = %d, want 400", res.Code)
	}

	if res := h.owner.do(http.MethodPost, base+"/disconnect", ""); res.Code != http.StatusOK {
		t.Fatalf("disconnect: status = %d", res.Code)
	}
	got = h.get(in.ID)
	if got.Connected || got.Status.State != "disconnected" {
		t.Errorf("after disconnect = %+v", got)
	}
	if s := h.platform.Sessions(); len(s) != 1 || !s[0].Disconnected() {
		t.Errorf("the session didn't disconnect cleanly")
	}
	if res := h.owner.do(http.MethodPost, base+"/move", `{"channelId":"3"}`); res.Code != http.StatusConflict {
		t.Errorf("move while disconnected: status = %d, want 409", res.Code)
	}
}

func TestDeletingAConnectedInstanceDisconnectsItFirst(t *testing.T) {
	h := newHost(t)
	in := h.create(loungeJSON)
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.owner.do(http.MethodPost, base+"/connect", "")
	h.waitFor(in.ID, "connected")

	if res := h.owner.do(http.MethodDelete, base, ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete: status = %d", res.Code)
	}
	if s := h.platform.Sessions(); len(s) != 1 || !s[0].Disconnected() {
		t.Errorf("the session didn't disconnect cleanly")
	}
	if res := h.owner.do(http.MethodGet, base, ""); res.Code != http.StatusNotFound {
		t.Errorf("get after delete: status = %d, want 404", res.Code)
	}
	if res := h.owner.do(http.MethodDelete, base, ""); res.Code != http.StatusNotFound {
		t.Errorf("delete twice: status = %d, want 404", res.Code)
	}
}

func TestAUserWithoutGrantsCantManageInstances(t *testing.T) {
	h := newHost(t)
	in := h.create(loungeJSON)
	hash, err := password.Hash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.CreateUser(t.Context(), "bob", hash, time.Now()); err != nil {
		t.Fatal(err)
	}
	bob := newClient(t, h.h)
	bob.do(http.MethodPost, "/api/v1/session", credentials("bob", "correct horse"))

	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	for _, r := range []struct{ method, target, body string }{
		{http.MethodPost, "/api/v1/instances", loungeJSON},
		{http.MethodPatch, base, `{"nickname":"Bob's Bot"}`},
		{http.MethodDelete, base, ""},
		{http.MethodPost, base + "/connect", ""},
	} {
		if res := bob.do(r.method, r.target, r.body); res.Code != http.StatusForbidden {
			t.Errorf("%s %s: status = %d, want 403", r.method, r.target, res.Code)
		}
	}
	if len(h.platform.Attempts()) != 0 {
		t.Error("a refused connect reached the Voice server")
	}
}

func TestAnEditWhileConnectedReachesTheNextReconnect(t *testing.T) {
	h := newHost(t)
	in := h.create(loungeJSON)
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.owner.do(http.MethodPost, base+"/connect", "")
	h.waitFor(in.ID, "connected")

	if res := h.owner.do(http.MethodPatch, base, `{"nickname":"Renamed Bot"}`); res.Code != http.StatusOK {
		t.Fatalf("edit: status = %d", res.Code)
	}
	h.platform.Sessions()[0].Drop(errors.New("connection timed out"))
	deadline := time.Now().Add(10 * time.Second)
	for len(h.platform.Attempts()) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the Instance didn't reconnect")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := h.platform.Attempts()[1].Config.Nickname; got != "Renamed Bot" {
		t.Errorf("reconnected as %q, want Renamed Bot", got)
	}
}

// behaviourBody is the behaviour settings of an Instance in the API.
type behaviourBody struct {
	TalkDuckVolume  int    `json:"talkDuckVolume"`
	SoundDuckVolume int    `json:"soundDuckVolume"`
	AloneMode       string `json:"aloneMode"`
	FollowUID       string `json:"followUid"`
	RememberChannel bool   `json:"rememberChannel"`
	ReturnAfterKick bool   `json:"returnAfterKick"`
}

func decodeBehaviour(t *testing.T, res *httptest.ResponseRecorder) behaviourBody {
	t.Helper()
	var b behaviourBody
	if err := json.NewDecoder(res.Body).Decode(&b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestANewInstanceBehavesAsThePRDSays(t *testing.T) {
	h := newHost(t)
	res := h.owner.do(http.MethodPost, "/api/v1/instances", loungeJSON)
	if res.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", res.Code, res.Body)
	}
	want := behaviourBody{TalkDuckVolume: 50, SoundDuckVolume: 30, AloneMode: "off", ReturnAfterKick: true}
	if got := decodeBehaviour(t, res); got != want {
		t.Errorf("behaviour = %+v, want %+v", got, want)
	}
}

func TestBehaviourSettingsAreEditedAndValidated(t *testing.T) {
	h := newHost(t)
	in := h.create(loungeJSON)
	target := fmt.Sprintf("/api/v1/instances/%d", in.ID)

	res := h.owner.do(http.MethodPatch, target, `{"talkDuckVolume":20,"soundDuckVolume":10,"aloneMode":"stop",
		"followUid":" uid-bob ","rememberChannel":true,"returnAfterKick":false}`)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", res.Code, res.Body)
	}
	want := behaviourBody{TalkDuckVolume: 20, SoundDuckVolume: 10, AloneMode: "stop", FollowUID: "uid-bob", RememberChannel: true}
	if got := decodeBehaviour(t, res); got != want {
		t.Errorf("behaviour = %+v, want %+v", got, want)
	}
	for name, body := range map[string]string{
		"talk duck above 100":   `{"talkDuckVolume":101}`,
		"sound duck below 0":    `{"soundDuckVolume":-1}`,
		"unknown Alone mode":    `{"aloneMode":"sleep"}`,
		"a long Voice identity": `{"followUid":"` + strings.Repeat("x", 256) + `"}`,
	} {
		if res := h.owner.do(http.MethodPatch, target, body); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, res.Code)
		}
	}
}

func TestAConnectedInstanceBehavesAsItsSettingsSayAtOnce(t *testing.T) {
	h := newHost(t)
	h.platform.Join(voice.Client{ID: "11", UID: "uid-bob", Nickname: "Bob", ChannelID: "3"})
	in := h.create(strings.Replace(loungeJSON, `"name"`, `"followUid":"uid-bob","name"`, 1))
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.owner.do(http.MethodPost, base+"/connect", "")
	h.waitFor(in.ID, "connected")
	deadline := time.Now().Add(5 * time.Second)
	for got := h.get(in.ID); got.Status.Channel == nil || got.Status.Channel.ID != "3"; got = h.get(in.ID) {
		if time.Now().After(deadline) {
			t.Fatalf("status = %+v, want it with Bob in Lounge", got.Status)
		}
		time.Sleep(time.Millisecond)
	}

	if res := h.owner.do(http.MethodPatch, base, `{"followUid":""}`); res.Code != http.StatusOK {
		t.Fatalf("edit: status = %d", res.Code)
	}
	h.platform.MoveClient("11", "2")
	time.Sleep(50 * time.Millisecond)
	if got := h.get(in.ID); got.Status.Channel == nil || got.Status.Channel.ID != "3" {
		t.Errorf("status = %+v, want it left in Lounge once it follows nobody", got.Status)
	}
}

func TestTheChannelCanBeGivenByID(t *testing.T) {
	h := newHost(t)
	in := h.create(`{"name":"Lounge","nickname":"Lounge Bot","serverAddress":"ts.example.org","channelId":"3"}`)
	if in.ChannelID != "3" || in.Channel != "" {
		t.Errorf("created = %+v, want channel ID 3", in)
	}
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.owner.do(http.MethodPost, base+"/connect", "")
	if got := h.waitFor(in.ID, "connected"); got.Status.Channel == nil || got.Status.Channel.Path != "Music/Lounge" {
		t.Errorf("connected = %+v, want in Music/Lounge", got.Status)
	}

	// Switching to a path clears the ID.
	res := h.owner.do(http.MethodPatch, base, `{"channel":"Music","channelId":""}`)
	if got := decodeInstance(t, res); res.Code != http.StatusOK || got.Channel != "Music" || got.ChannelID != "" {
		t.Errorf("after switching to a path: status %d, %+v", res.Code, got)
	}
}
