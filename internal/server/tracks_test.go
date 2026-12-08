package server_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/password"
)

type trackBody struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album"`
	DurationMs int64  `json:"durationMs"`
	FolderID   *int64 `json:"folderId"`
	HasCover   bool   `json:"hasCover"`
	AddedBy    *struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	} `json:"addedBy"`
	// Duplicate marks an upload that was already a Track in its folder:
	// the Track is the existing one.
	Duplicate bool `json:"duplicate"`
}

type upload struct{ name, content string }

// upload sends files in one multipart request.
func (c *client) upload(files ...upload) (int, []trackBody, string) {
	c.t.Helper()
	return c.uploadTo(0, files...)
}

// uploadTo sends files in one multipart request into a folder, or to the
// top of the Library for 0.
func (c *client) uploadTo(folder int64, files ...upload) (int, []trackBody, string) {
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
	target := "/api/v1/tracks"
	if folder != 0 {
		target += fmt.Sprintf("?folder=%d", folder)
	}
	res := c.do(http.MethodPost, target, body.String(), "Content-Type", mw.FormDataContentType())
	var out []trackBody
	if res.Code == http.StatusCreated || res.Code == http.StatusOK {
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
			c.t.Fatal(err)
		}
	}
	return res.Code, out, res.Body.String()
}

func (h *host) tracks() []trackBody {
	h.t.Helper()
	res := h.owner.do(http.MethodGet, "/api/v1/tracks", "")
	var out []trackBody
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &out) != nil {
		h.t.Fatalf("list tracks: status = %d, body %s", res.Code, res.Body)
	}
	return out
}

// blobNames lists the blob store's directory.
func (h *host) blobNames() []string {
	h.t.Helper()
	entries, err := os.ReadDir(h.blobs)
	if err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

var blobName = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestAnUploadIsStoredOpaquelyByItsHash(t *testing.T) {
	h := newHost(t)
	const song = "some music bytes"

	code, got, body := h.owner.upload(upload{"Some Band - Song.mp3", song})
	if code != http.StatusCreated || len(got) != 1 {
		t.Fatalf("upload: status = %d, body %s", code, body)
	}
	if got[0].Title != "Some Band - Song" || got[0].DurationMs != 3000 {
		t.Errorf("track = %+v, want titled after the file, 3 s long", got[0])
	}
	if names := h.blobNames(); len(names) != 1 || names[0] != sha(song) {
		t.Fatalf("blob store holds %v, want only %s", names, sha(song))
	}
	b, err := os.ReadFile(filepath.Join(h.blobs, sha(song)))
	if err != nil || string(b) != song {
		t.Errorf("blob = %q, %v; want the upload unchanged", b, err)
	}

	// The same audio in another folder is a second Track on the same blob.
	other := h.owner.folder("Other", 0)
	if code, _, body := h.owner.uploadTo(other.ID, upload{"copy.mp3", song}); code != http.StatusCreated {
		t.Fatalf("second upload: status = %d, body %s", code, body)
	}
	if names := h.blobNames(); len(names) != 1 {
		t.Errorf("blob store holds %v after an identical upload, want one blob", names)
	}
	if n := len(h.tracks()); n != 2 {
		t.Errorf("tracks = %d, want 2", n)
	}
}

func TestSeveralFilesUploadInOneRequestWithTheirTags(t *testing.T) {
	h := newHost(t)
	code, got, body := h.owner.upload(
		upload{"a.flac", "tags:Song A|Band|Album"},
		upload{"b.ogg", "plain"},
	)
	if code != http.StatusCreated || len(got) != 2 {
		t.Fatalf("upload: status = %d, body %s", code, body)
	}
	if got[0].Title != "Song A" || got[0].Artist != "Band" || got[0].Album != "Album" {
		t.Errorf("first track = %+v, want its tags", got[0])
	}
	if got[1].Title != "b" {
		t.Errorf("second track = %+v, want titled after its file", got[1])
	}
	names := h.blobNames()
	if len(names) != 2 {
		t.Errorf("blob store holds %v, want two hashes", names)
	}
	for _, n := range names {
		if !blobName.MatchString(n) {
			t.Errorf("blob store holds %q, which isn't a SHA-256", n)
		}
	}
}

func TestAFileWithoutAudioIsRefusedAndNotKept(t *testing.T) {
	h := newHost(t)
	code, _, body := h.owner.upload(upload{"notes.txt", "not audio, just notes"})
	if code != http.StatusUnsupportedMediaType {
		t.Fatalf("upload: status = %d, body %s, want 415", code, body)
	}
	if names := h.blobNames(); len(names) != 0 {
		t.Errorf("blob store holds %v, want nothing", names)
	}
	if n := len(h.tracks()); n != 0 {
		t.Errorf("tracks = %d, want none", n)
	}
	if code, _, _ := h.owner.upload(); code != http.StatusBadRequest {
		t.Errorf("upload without files: status = %d, want 400", code)
	}
}

func TestAnUploadedTrackPlaysOnAConnectedInstance(t *testing.T) {
	h := newHost(t)
	_, tracks, _ := h.owner.upload(upload{"Song.mp3", "music"})
	tr := tracks[0]
	in := h.create(loungeJSON)
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	play := fmt.Sprintf(`{"trackId":%d}`, tr.ID)

	if res := h.owner.do(http.MethodPost, base+"/play", play); res.Code != http.StatusConflict {
		t.Errorf("play while disconnected: status = %d, want 409", res.Code)
	}
	h.owner.do(http.MethodPost, base+"/connect", "")
	h.waitFor(in.ID, "connected")
	if res := h.owner.do(http.MethodPost, base+"/play", `{"trackId":999}`); res.Code != http.StatusNotFound {
		t.Errorf("play a missing Track: status = %d, want 404", res.Code)
	}

	res := h.owner.do(http.MethodPost, base+"/play", play)
	if res.Code != http.StatusOK {
		t.Fatalf("play: status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeInstance(t, res); got.Status.Playing == nil || got.Status.Playing.ID != tr.ID || got.Status.Playing.Title != "Song" {
		t.Errorf("after play: status = %+v, want playing the Track", got.Status)
	}
	session := h.platform.Live()[0]
	deadline := time.Now().Add(5 * time.Second)
	for len(session.Audio()) < 5 {
		if time.Now().After(deadline) {
			t.Fatal("no audio reached the Voice server")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if res := h.owner.do(http.MethodPost, base+"/stop", ""); res.Code != http.StatusOK {
		t.Fatalf("stop: status = %d", res.Code)
	}
	if got := h.get(in.ID); got.Status.Playing != nil {
		t.Errorf("after stop: playing %+v, want nothing", got.Status.Playing)
	}
}

func TestVolumeIsKeptPerInstance(t *testing.T) {
	h := newHost(t)
	in := h.create(loungeJSON)
	other := h.create(loungeJSON)
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	if in.Volume != 50 {
		t.Errorf("a new Instance's volume = %d, want 50", in.Volume)
	}

	res := h.owner.do(http.MethodPost, base+"/volume", `{"volume":30}`)
	if res.Code != http.StatusOK {
		t.Fatalf("volume: status = %d, body %s", res.Code, res.Body)
	}
	if got := h.get(in.ID); got.Volume != 30 {
		t.Errorf("volume = %d, want 30", got.Volume)
	}
	if got := h.get(other.ID); got.Volume != 50 {
		t.Errorf("the other Instance's volume = %d, want 50", got.Volume)
	}
	for _, bad := range []string{`{"volume":101}`, `{"volume":-1}`, `{}`} {
		if res := h.owner.do(http.MethodPost, base+"/volume", bad); res.Code != http.StatusBadRequest {
			t.Errorf("volume %s: status = %d, want 400", bad, res.Code)
		}
	}
}

func TestAUserWithoutGrantsCantUploadOrPlay(t *testing.T) {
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

	if code, _, _ := bob.upload(upload{"a.mp3", "music"}); code != http.StatusForbidden {
		t.Errorf("upload: status = %d, want 403", code)
	}
	if len(h.blobNames()) != 0 {
		t.Error("a refused upload reached the blob store")
	}
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	for _, path := range []string{"/play", "/stop", "/volume"} {
		if res := bob.do(http.MethodPost, base+path, `{}`); res.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403", path, res.Code)
		}
	}
}
