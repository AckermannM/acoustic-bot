package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// soundUpload is POST /api/v1/sounds's answer.
type soundUpload struct {
	Added    []soundBody `json:"added"`
	Rejected []struct {
		File   string `json:"file"`
		Reason string `json:"reason"`
	} `json:"rejected"`
}

// uploadSounds sends files as Sounds in one multipart request.
func (c *client) uploadSounds(files ...upload) (int, soundUpload, string) {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, f := range files {
		w, err := mw.CreateFormFile("file", f.name)
		if err != nil {
			c.t.Fatal(err)
		}
		if _, err := w.Write([]byte(f.content)); err != nil {
			c.t.Fatal(err)
		}
	}
	mw.Close()
	res := c.do(http.MethodPost, "/api/v1/sounds", body.String(), "Content-Type", mw.FormDataContentType())
	var out soundUpload
	if res.Code == http.StatusCreated || res.Code == http.StatusOK {
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
			c.t.Fatal(err)
		}
	}
	return res.Code, out, res.Body.String()
}

func TestAnUploadAddsASoundPerAudioFileAndListsTheRejected(t *testing.T) {
	h := newHost(t)

	code, got, body := h.owner.uploadSounds(
		upload{"Airhorn.mp3", "length:2s airhorn"},
		upload{"notes.txt", "not audio"},
		upload{"Long speech.ogg", "length:20s speech"},
		upload{"rimshot.wav", "length:1500ms rimshot"},
	)
	if code != http.StatusCreated {
		t.Fatalf("upload: status = %d, body %s; want 201", code, body)
	}
	if len(got.Added) != 2 || got.Added[0].Name != "Airhorn" || got.Added[0].DurationMs != 2000 ||
		got.Added[1].Name != "rimshot" || got.Added[0].AddedBy == nil || got.Added[0].AddedBy.Username != "alice" {
		t.Errorf("added = %+v, want the Airhorn and the rimshot, named after their files, added by alice", got.Added)
	}
	if len(got.Rejected) != 2 ||
		got.Rejected[0].File != "notes.txt" || !strings.Contains(got.Rejected[0].Reason, "audio") ||
		got.Rejected[1].File != "Long speech.ogg" || !strings.Contains(got.Rejected[1].Reason, "15 s") {
		t.Errorf("rejected = %+v, want notes.txt as no audio and the speech over the 15 s maximum", got.Rejected)
	}
	if list := h.owner.sounds(); len(list) != 2 {
		t.Errorf("Sounds = %+v, want the Airhorn and the rimshot", list)
	}
	if n := len(h.blobNames()); n != 2 {
		t.Errorf("blob store holds %d blobs, want one per Sound; nothing rejected is kept", n)
	}
}

func TestASoundSharesItsBlobWithATrackAndTheBlobGoesWithTheLastOfThem(t *testing.T) {
	h := newHost(t)
	const clip = "length:2s the same clip"
	_, tracks, _ := h.owner.upload(upload{"clip.mp3", clip})
	_, first, _ := h.owner.uploadSounds(upload{"Clip.mp3", clip})
	_, second, _ := h.owner.uploadSounds(upload{"Clip again.mp3", clip})
	if len(first.Added) != 1 || len(second.Added) != 1 {
		t.Fatalf("uploads = %+v, %+v; want a Sound each", first, second)
	}
	if names := h.blobNames(); len(names) != 1 || names[0] != sha(clip) {
		t.Fatalf("blob store holds %v, want the clip once", names)
	}

	del := func(target string) {
		t.Helper()
		if res := h.owner.do(http.MethodDelete, target, ""); res.Code != http.StatusNoContent {
			t.Fatalf("DELETE %s: status = %d, body %s; want 204", target, res.Code, res.Body)
		}
	}
	del(fmt.Sprintf("/api/v1/sounds/%d", first.Added[0].ID))
	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/sounds/%d", first.Added[0].ID), ""); res.Code != http.StatusNotFound {
		t.Errorf("delete it again: status = %d, want 404", res.Code)
	}
	del(fmt.Sprintf("/api/v1/sounds/%d", second.Added[0].ID))
	if list := h.owner.sounds(); len(list) != 0 {
		t.Errorf("Sounds = %+v, want none", list)
	}
	if n := len(h.blobNames()); n != 1 {
		t.Errorf("both Sounds deleted: %d blobs, want the clip kept for its Track", n)
	}
	del(fmt.Sprintf("/api/v1/tracks/%d", tracks[0].ID))
	if names := h.blobNames(); len(names) != 0 {
		t.Errorf("the Track deleted too: blob store holds %v, want nothing", names)
	}
}

func TestASoundIsRenamedAndGivenAVolumeForEveryoneToSee(t *testing.T) {
	h := newHost(t)
	_, up, _ := h.owner.uploadSounds(upload{"airhorn.mp3", "airhorn"})
	target := fmt.Sprintf("/api/v1/sounds/%d", up.Added[0].ID)
	events := h.events(h.owner)

	res := h.owner.do(http.MethodPatch, target, `{"name":"  Airhorn  ","volume":80}`)
	if got := decodeAs[soundBody](t, res); res.Code != http.StatusOK || got.Name != "Airhorn" || got.Volume == nil || *got.Volume != 80 {
		t.Fatalf("rename and set 80 %%: status = %d, body %s", res.Code, res.Body)
	}
	if e := events.next(); e.Type != "sounds" {
		t.Errorf("next event = %+v, want sounds", e)
	}
	if list := h.owner.sounds(); list[0].Name != "Airhorn" || list[0].Volume == nil || *list[0].Volume != 80 {
		t.Errorf("Sounds = %+v, want the Airhorn at 80 %%", list)
	}

	// The name alone leaves the volume; a null volume is the default.
	res = h.owner.do(http.MethodPatch, target, `{"name":"Horn"}`)
	if got := decodeAs[soundBody](t, res); got.Name != "Horn" || got.Volume == nil || *got.Volume != 80 {
		t.Errorf("rename only: status = %d, body %s; want Horn still at 80 %%", res.Code, res.Body)
	}
	res = h.owner.do(http.MethodPatch, target, `{"volume":null}`)
	if got := decodeAs[soundBody](t, res); got.Name != "Horn" || got.Volume != nil {
		t.Errorf("volume null: status = %d, body %s; want Horn at the default", res.Code, res.Body)
	}

	for _, bad := range []string{`{"volume":0}`, `{"volume":101}`, `{"name":"  "}`} {
		if res := h.owner.do(http.MethodPatch, target, bad); res.Code != http.StatusBadRequest {
			t.Errorf("PATCH %s: status = %d, want 400", bad, res.Code)
		}
	}
	if res := h.owner.do(http.MethodPatch, "/api/v1/sounds/999", `{"name":"x"}`); res.Code != http.StatusNotFound {
		t.Errorf("PATCH a missing Sound: status = %d, want 404", res.Code)
	}
}

func TestEveryWriteToSoundsNeedsManageSoundsAndTheSoundboard(t *testing.T) {
	h := newHost(t)
	_, up, _ := h.owner.uploadSounds(upload{"airhorn.mp3", "airhorn"})
	target := fmt.Sprintf("/api/v1/sounds/%d", up.Added[0].ID)
	// A Listener may play a Sound, and list them, but not manage them.
	listener, lu := h.addUser("pat")
	h.grant(toUser(h.role("Listener"), lu))

	writes := func(c *client) map[string]int {
		code, _, _ := c.uploadSounds(upload{"rimshot.wav", "rimshot"})
		return map[string]int{
			"upload": code,
			"edit":   c.do(http.MethodPatch, target, `{"name":"Horn"}`).Code,
			"delete": c.do(http.MethodDelete, target, "").Code,
		}
	}
	for what, code := range writes(listener) {
		if code != http.StatusForbidden {
			t.Errorf("a Listener's %s: status = %d, want 403", what, code)
		}
	}
	if list := h.owner.sounds(); len(list) != 1 || list[0].Name != "airhorn" {
		t.Errorf("Sounds = %+v, want the airhorn as it was", list)
	}

	h.owner.setFeature("soundboard", false)
	for what, code := range writes(h.owner) {
		if code != http.StatusConflict {
			t.Errorf("the Owner's %s with the soundboard off: status = %d, want 409", what, code)
		}
	}
	if res := h.owner.do(http.MethodGet, "/api/v1/settings/soundboard", ""); res.Code != http.StatusConflict {
		t.Errorf("the Soundboard card's setting with the soundboard off: status = %d, want 409", res.Code)
	}
}

func TestTheActivityLogShowsWhoAddedEditedAndDeletedASound(t *testing.T) {
	h := newHost(t)
	_, up, _ := h.owner.uploadSounds(upload{"airhorn.mp3", "airhorn"}, upload{"notes.txt", "not audio"})
	target := fmt.Sprintf("/api/v1/sounds/%d", up.Added[0].ID)
	h.owner.do(http.MethodPatch, target, `{"name":"Airhorn"}`)
	h.owner.do(http.MethodDelete, target, "")

	got := h.activityLines()
	want := []string{"alice sound.added airhorn", "alice sound.edited Airhorn", "alice sound.deleted Airhorn"}
	if !slices.Equal(got[len(got)-3:], want) {
		t.Errorf("activity = %q, want it to end with %q", got, want)
	}
}

func TestTheMaximumSoundLengthIsValidatedAndBindsOnlyNewUploads(t *testing.T) {
	h := newHost(t)
	h.owner.uploadSounds(upload{"Speech.ogg", "length:10s speech"})

	res := h.owner.do(http.MethodGet, "/api/v1/settings/soundboard", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"maxLengthSeconds":15`) {
		t.Errorf("GET soundboard: status = %d, body %s; want the default 15 s", res.Code, res.Body)
	}
	for _, bad := range []string{`{"maxLengthSeconds":0}`, `{"maxLengthSeconds":61}`, `{"maxLengthSeconds":"5"}`} {
		if res := h.owner.do(http.MethodPut, "/api/v1/settings/soundboard", bad); res.Code != http.StatusBadRequest {
			t.Errorf("PUT %s: status = %d, want 400", bad, res.Code)
		}
	}
	res = h.owner.do(http.MethodPut, "/api/v1/settings/soundboard", `{"maxLengthSeconds":5}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"maxLengthSeconds":5`) {
		t.Fatalf("PUT 5 s: status = %d, body %s", res.Code, res.Body)
	}

	_, got, body := h.owner.uploadSounds(upload{"Speech again.ogg", "length:10s speech again"})
	if len(got.Rejected) != 1 || !strings.Contains(got.Rejected[0].Reason, "5 s") {
		t.Errorf("10 s upload under a 5 s maximum: body %s; want it rejected naming 5 s", body)
	}
	if list := h.owner.sounds(); len(list) != 1 || list[0].DurationMs != 10000 {
		t.Errorf("Sounds = %+v, want the 10 s Speech kept", list)
	}

	sam, _ := h.addUser("sam")
	if res := sam.do(http.MethodPut, "/api/v1/settings/soundboard", `{"maxLengthSeconds":30}`); res.Code != http.StatusForbidden {
		t.Errorf("without edit Host settings: status = %d, want 403", res.Code)
	}
}

func TestASoundLongerThanALoweredMaximumStillPlays(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.joinAs(h.owner, lounge)
	_, up, body := h.owner.uploadSounds(upload{"Speech.ogg", "length:10s speech"})
	if len(up.Added) != 1 {
		t.Fatalf("upload: body %s; want the Speech added", body)
	}
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/soundboard", `{"maxLengthSeconds":5}`); res.Code != http.StatusOK {
		t.Fatalf("PUT 5 s: status = %d, body %s", res.Code, res.Body)
	}

	if code := playSound(h.owner, up.Added[0].ID, lounge.ID); code != http.StatusOK {
		t.Fatalf("play the 10 s Speech under a 5 s maximum: status = %d, want 200", code)
	}
	h.waitSound(lounge.ID, "Speech")
	stopSound(h.owner, lounge.ID)
	h.waitSound(lounge.ID, "")
}

func TestADeletedSoundThatIsPlayingPlaysOut(t *testing.T) {
	h := newSoundHost(t)
	lounge := h.connected(loungeJSON)
	h.joinAs(h.owner, lounge)
	playSound(h.owner, h.rimshot, lounge.ID)
	h.waitSound(lounge.ID, "Rimshot")

	if res := h.owner.do(http.MethodDelete, fmt.Sprintf("/api/v1/sounds/%d", h.rimshot), ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete: status = %d, body %s; want 204", res.Code, res.Body)
	}
	for _, s := range h.owner.sounds() {
		if s.ID == h.rimshot {
			t.Errorf("Sounds = %+v, want the Rimshot gone", h.owner.sounds())
		}
	}
	if s := h.get(lounge.ID).Status.Sound; s == nil || s.Name != "Rimshot" {
		t.Errorf("after the delete: Sound %+v, want the Rimshot playing on", s)
	}
	h.rim.endLatest()
	h.waitSound(lounge.ID, "")
}
