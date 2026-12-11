package server_test

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// saver is a fake server.Downloads on a real store: "https://x/none" is
// refused as no Egress would take it, "https://x/off" as if downloading
// links went off before it started, "https://x/stopped" saves one Track
// and stops before two more as if it went off meanwhile,
// "https://x/nothing" saves none as its one item tried failed before it
// went off, "https://x/list" is the playlist "The List" of two items,
// offered before it is saved, and any other link becomes a Track named
// after it. Saving a Stream makes a Track from it; a refresh adds one
// Track named "fresh".
type saver struct {
	db *store.Store
	mu sync.Mutex
	// asked are "download|save|refresh <link or ID> for <user>".
	asked []string
	// hold, if set, lets each playlist item be saved; waiting hears
	// of each item that waits for it.
	hold    chan struct{}
	waiting chan int
}

// lateQueue is the Instances, once the Host started them.
type lateQueue struct{ m *instance.Manager }

func (q *lateQueue) Saved(job int64, link string, t instance.Track) { q.m.Saved(job, link, t) }
func (q *lateQueue) Unpend(job int64, link string)                  { q.m.Unpend(job, link) }
func (q *lateQueue) ForgetPending(job int64, keep string)           { q.m.ForgetPending(job, keep) }

const saverBlob = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func (s *saver) ask(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, what)
}

func (s *saver) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.asked...)
}

func (s *saver) Look(ctx context.Context, link string, user int64, _ access.Set) (downloads.Result, *downloads.Listing, error) {
	s.ask(fmt.Sprintf("download %s for %d", link, user))
	switch link {
	case "https://x/none":
		return downloads.Result{}, nil, egress.ErrNoEgress
	case "https://x/off":
		return downloads.Result{}, nil, downloads.ErrOff
	case "https://x/nothing":
		return downloads.Result{Failed: 1, Stopped: 2}, nil, nil
	case "https://x/list":
		l := &downloads.Listing{Name: "The List", Items: 2, Count: 2}
		for i := range 2 {
			l.Entries = append(l.Entries, downloads.Entry{Link: fmt.Sprintf("https://x/list/%d", i), Title: fmt.Sprintf("Item %d", i)})
		}
		return downloads.Result{}, l, nil
	}
	t, err := s.db.CreateTrack(ctx, saverBlob, 0, store.TrackMeta{Title: strings.TrimPrefix(link, "https://x/"), SourceURL: link}, user, time.Now())
	if err != nil {
		return downloads.Result{}, nil, err
	}
	res := downloads.Result{Tracks: []store.Track{t}, Added: 1, List: listOf(link)}
	if link == "https://x/stopped" {
		res.Stopped = 2
	}
	return res, nil, nil
}

func (s *saver) BeginPlaylist(ctx context.Context, l *downloads.Listing, user int64) (*downloads.PlaylistSave, error) {
	s.ask(fmt.Sprintf("save playlist %s for %d", l.Name, user))
	p, err := s.db.CreateLinkPlaylist(ctx, l.Name, "https://x/list", nil, user, time.Now())
	if err != nil {
		return nil, err
	}
	return &downloads.PlaylistSave{Playlist: p}, nil
}

// SaveItem saves the list's i-th item, once the test lets it if hold is
// set.
func (s *saver) SaveItem(ctx context.Context, ps *downloads.PlaylistSave, i int) (store.Track, bool, error) {
	if s.hold != nil {
		if s.waiting != nil {
			s.waiting <- i
		}
		select {
		case <-s.hold:
		case <-ctx.Done():
			return store.Track{}, false, ctx.Err()
		}
	}
	link := fmt.Sprintf("https://x/list/%d", i)
	t, err := s.db.CreateTrack(ctx, saverBlob, 0, store.TrackMeta{Title: fmt.Sprintf("Item %d", i), SourceURL: link}, ps.Playlist.CreatedBy, time.Now())
	if err != nil {
		return store.Track{}, false, err
	}
	return t, true, s.db.AppendToPlaylist(ctx, ps.Playlist.ID, []int64{t.ID})
}

func (s *saver) SaveStream(ctx context.Context, t instance.Track, user int64) (store.Track, bool, error) {
	s.ask(fmt.Sprintf("save %s for %d", t.URL, user))
	tr, err := s.db.CreateTrack(ctx, saverBlob, 0, store.TrackMeta{Title: t.Title, SourceURL: t.URL}, user, time.Now())
	return tr, err == nil, err
}

func (s *saver) Refresh(ctx context.Context, id, user int64) (downloads.Result, error) {
	s.ask(fmt.Sprintf("refresh %d for %d", id, user))
	t, err := s.db.CreateTrack(ctx, saverBlob, 0, store.TrackMeta{Title: "fresh", SourceURL: "https://x/fresh"}, user, time.Now())
	if err != nil {
		return downloads.Result{}, err
	}
	if err := s.db.AppendToPlaylist(ctx, id, []int64{t.ID}); err != nil {
		return downloads.Result{}, err
	}
	p, err := s.db.Playlist(ctx, id)
	if err != nil {
		return downloads.Result{}, err
	}
	return downloads.Result{Tracks: []store.Track{t}, Playlist: &p, Added: 1}, nil
}

// newSaveHost is newLinkHost with a fake Downloads as well.
func newSaveHost(t *testing.T) (*host, *saver, string) {
	t.Helper()
	db := openStore(t)
	s := &saver{db: db}
	o := options(t, db)
	q := &lateQueue{}
	o.Jobs = linkjobs.New(linkjobs.Options{Streams: &links{}, Saves: s, Queue: q,
		Playable: instance.Library{Store: db, TrackPath: o.Blobs.Path}.Playable})
	o.Downloads = s
	h := startHost(t, db, newPlatform(), o, nil)
	q.m = h.m
	if res := h.owner.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	in := h.create(loungeJSON)
	base := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.mustDo(http.MethodPost, base+"/connect", "")
	h.waitFor(in.ID, "connected")
	return h, s, base
}

type savedBody struct {
	Instance streamedBody `json:"instance"`
	Added    int          `json:"added"`
	Failed   int          `json:"failed"`
	Stopped  int          `json:"stopped"`
	Reason   string       `json:"reason"`
	Playlist *struct {
		ID int64 `json:"id"`
	} `json:"playlist"`
	Tracks []struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	} `json:"tracks"`
}

func TestPlayAndSaveDownloadsALinkToTheLibraryAndPlaysIt(t *testing.T) {
	h, s, base := newSaveHost(t)

	res := h.owner.do(http.MethodPost, base+"/downloads", `{"url":"https://x/song"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("play & save: status = %d, body %s", res.Code, res.Body)
	}
	got := decodeAs[savedBody](t, res)
	if p := got.Instance.Status.Playing; p == nil || p.Stream || p.Title != "song" {
		t.Errorf("playing %+v, want the saved Track", p)
	}
	if got.Added != 1 || len(got.Tracks) != 1 || got.Tracks[0].Title != "song" {
		t.Errorf("saved = %+v", got)
	}
	res = h.owner.do(http.MethodPost, base+"/downloads", `{"url":"https://x/other","queue":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("save & queue: status = %d, body %s", res.Code, res.Body)
	}
	if q := decodeAs[savedBody](t, res).Instance.Status.Queue; len(q) != 1 || q[0].Track.Title != "other" || q[0].By != "alice" {
		t.Errorf("queue = %+v", q)
	}
	if a := s.got(); len(a) != 2 || !strings.HasPrefix(a[0], "download https://x/song for ") || strings.HasSuffix(a[0], " for 0") {
		t.Errorf("asked %q, want alice's downloads", a)
	}
}

func TestPlayAndSaveNeedsDownloadToLibraryAndControl(t *testing.T) {
	h, s, base := newSaveHost(t)
	for i, perms := range [][]string{{"links.download"}, {"playback.control"}, {"links.stream", "playback.control"}, {"links.download", "playback.control"}} {
		name := strings.Join(perms, " and ")
		res := h.owner.do(http.MethodPost, "/api/v1/roles", mustJSON(map[string]any{"name": fmt.Sprintf("Role %d", i), "permissions": perms}))
		if res.Code != http.StatusCreated {
			t.Fatalf("create Role: status = %d, body %s", res.Code, res.Body)
		}
		role := decodeAs[roleBody](t, res)
		c, u := h.addUser(fmt.Sprintf("user%d", i))
		h.grant(toUser(role, u))
		want := http.StatusForbidden
		if i == 3 {
			want = http.StatusOK
		}
		if res := c.do(http.MethodPost, base+"/downloads", `{"url":"https://x/song"}`); res.Code != want {
			t.Errorf("with %s: status = %d, want %d (body %s)", name, res.Code, want, res.Body)
		}
	}
	if n := len(s.got()); n != 1 {
		t.Errorf("%d downloads, want only the one allowed", n)
	}
}

func TestARefusedDownloadSaysWhy(t *testing.T) {
	h, _, base := newSaveHost(t)
	res := h.owner.do(http.MethodPost, base+"/downloads", `{"url":"https://x/none"}`)
	if res.Code != http.StatusUnprocessableEntity || !strings.Contains(res.Body.String(), "no egress available to you") {
		t.Errorf("status = %d, body %s; want 422 saying why", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPost, base+"/downloads", `{}`); res.Code != http.StatusBadRequest {
		t.Errorf("no link: status = %d, want 400", res.Code)
	}
}

type savedStreamBody struct {
	Track struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	} `json:"track"`
	Added bool `json:"added"`
}

func TestTheStreamThatPlaysIsSavedToTheLibrary(t *testing.T) {
	h, s, base := newSaveHost(t)
	if res := h.owner.do(http.MethodPost, base+"/now-playing/save", ""); res.Code != http.StatusConflict {
		t.Errorf("with nothing playing: status = %d, want 409 (body %s)", res.Code, res.Body)
	}
	h.mustDo(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)

	// A Listener given Download to Library may save it, without control.
	res := h.owner.do(http.MethodPost, "/api/v1/roles", mustJSON(map[string]any{"name": "Savers", "permissions": []string{"links.download"}}))
	role := decodeAs[roleBody](t, res)
	bob, u := h.addUser("bob")
	h.grant(toUser(role, u))
	res = bob.do(http.MethodPost, base+"/now-playing/save", "")
	if res.Code != http.StatusOK {
		t.Fatalf("save: status = %d, body %s", res.Code, res.Body)
	}
	got := decodeAs[savedStreamBody](t, res)
	if !got.Added || got.Track.Title != "song" || got.Track.ID == 0 {
		t.Errorf("saved = %+v", got)
	}
	if a := s.got(); len(a) != 1 || a[0] != fmt.Sprintf("save https://x/song for %d", u.ID) {
		t.Errorf("asked %q, want bob's save of the Stream", a)
	}
	carol, _ := h.addUser("carol")
	if res := carol.do(http.MethodPost, base+"/now-playing/save", ""); res.Code != http.StatusForbidden {
		t.Errorf("without Download to Library: status = %d, want 403", res.Code)
	}
}

func TestAPlaylistFromALinkIsRefreshedByHand(t *testing.T) {
	h, s, _ := newSaveHost(t)
	ctx := t.Context()
	owner, err := h.db.UserByUsername(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	p, err := h.db.CreateLinkPlaylist(ctx, "Road trip", "https://x/playlist", nil, owner.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	res := h.owner.do(http.MethodGet, fmt.Sprintf("/api/v1/playlists/%d", p.ID), "")
	if !strings.Contains(res.Body.String(), `"sourceUrl":"https://x/playlist"`) {
		t.Errorf("Playlist = %s, want its source URL", res.Body)
	}
	res = h.owner.do(http.MethodPost, fmt.Sprintf("/api/v1/playlists/%d/refresh", p.ID), "")
	if res.Code != http.StatusOK {
		t.Fatalf("refresh: status = %d, body %s", res.Code, res.Body)
	}
	body := res.Body.String()
	if !strings.Contains(body, `"added":1`) || !strings.Contains(body, `"length":1`) {
		t.Errorf("refresh = %s, want one new Track", body)
	}
	if a := s.got(); len(a) != 1 || a[0] != fmt.Sprintf("refresh %d for %d", p.ID, owner.ID) {
		t.Errorf("asked %q", a)
	}

	// Refreshing changes the Playlist: it needs Download to Library and
	// edit own or any.
	for i, perms := range [][]string{{"links.download"}, {"playlists.edit.any"}, {"links.download", "playlists.edit.own"}} {
		res := h.owner.do(http.MethodPost, "/api/v1/roles", mustJSON(map[string]any{"name": fmt.Sprintf("R%d", i), "permissions": perms}))
		role := decodeAs[roleBody](t, res)
		c, u := h.addUser(fmt.Sprintf("u%d", i))
		h.grant(toUser(role, u))
		if res := c.do(http.MethodPost, fmt.Sprintf("/api/v1/playlists/%d/refresh", p.ID), ""); res.Code != http.StatusForbidden {
			t.Errorf("with %v: status = %d, want 403", perms, res.Code)
		}
	}
	if n := len(s.got()); n != 1 {
		t.Errorf("%d refreshes, want 1", n)
	}
}

func TestOnlyAPlaylistFromALinkCanBeRefreshed(t *testing.T) {
	db := openStore(t)
	o := options(t, db)
	o.Downloads = downloads.New(downloads.Options{Store: db, Blobs: o.Blobs})
	h := startHost(t, db, newPlatform(), o, nil)
	if res := h.owner.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	res := h.owner.do(http.MethodPost, "/api/v1/playlists", `{"name":"By hand"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPost, "/api/v1/playlists/1/refresh", ""); res.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409 (body %s)", res.Code, res.Body)
	}
}

func TestThePlaylistLinkCapIsAHostSetting(t *testing.T) {
	h := newHost(t)
	res := h.owner.do(http.MethodGet, "/api/v1/settings/links", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"playlistMax":100`) {
		t.Fatalf("default: status = %d, body %s; want 100", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/links", `{"playlistMax":25}`); res.Code != http.StatusOK {
		t.Fatalf("set: status = %d, body %s", res.Code, res.Body)
	}
	if res := h.owner.do(http.MethodGet, "/api/v1/settings/links", ""); !strings.Contains(res.Body.String(), `"playlistMax":25`) {
		t.Errorf("after set: body %s", res.Body)
	}
	if res := h.owner.do(http.MethodPut, "/api/v1/settings/links", `{"playlistMax":0}`); res.Code != http.StatusBadRequest {
		t.Errorf("0: status = %d, want 400", res.Code)
	}
	bob, u := h.addUser("bob")
	h.grant(toUser(h.role("Curator"), u))
	if res := bob.do(http.MethodPut, "/api/v1/settings/links", `{"playlistMax":1}`); res.Code != http.StatusForbidden {
		t.Errorf("a Curator sets the cap: status = %d, want 403", res.Code)
	}
}

func TestYouTubeCookiesAreAnOptionalOwnerSettingNeverShownAgain(t *testing.T) {
	db := openStore(t)
	o := options(t, db)
	o.Cookies = ytdlp.Cookies{Path: filepath.Join(t.TempDir(), "cookies.txt")}
	h := startHost(t, db, newPlatform(), o, nil)
	if res := h.owner.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	const path = "/api/v1/settings/ytdlp/cookies"
	if res := h.owner.do(http.MethodGet, path, ""); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"set":false`) {
		t.Fatalf("default: status = %d, body %s; want none set", res.Code, res.Body)
	}
	const secret = "# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t0\tSID\tthrowaway-secret\n"
	if res := h.owner.do(http.MethodPut, path, mustJSON(map[string]string{"cookies": secret})); res.Code != http.StatusOK {
		t.Fatalf("save: status = %d, body %s", res.Code, res.Body)
	}
	res := h.owner.do(http.MethodGet, path, "")
	if !strings.Contains(res.Body.String(), `"set":true`) || strings.Contains(res.Body.String(), "throwaway-secret") {
		t.Errorf("after save: body %s; want set, without the cookies", res.Body)
	}
	if !o.Cookies.Set() {
		t.Error("the cookies weren't saved for yt-dlp")
	}
	if res := h.owner.do(http.MethodPut, path, `{"cookies":" "}`); res.Code != http.StatusBadRequest {
		t.Errorf("empty: status = %d, want 400", res.Code)
	}
	bob, u := h.addUser("bob")
	h.grant(toUser(h.role("Admin"), u))
	for _, m := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		if res := bob.do(m, path, mustJSON(map[string]string{"cookies": "x"})); res.Code != http.StatusForbidden {
			t.Errorf("an Admin's %s: status = %d, want 403", m, res.Code)
		}
	}
	if res := h.owner.do(http.MethodDelete, path, ""); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"set":false`) {
		t.Errorf("delete: status = %d, body %s", res.Code, res.Body)
	}
	if o.Cookies.Set() {
		t.Error("the cookies are still there")
	}
}

const downloadsOff = "An Owner turned off downloading links in Host settings."

func TestWithDownloadingLinksOffNobodySavesALinkOwnersIncluded(t *testing.T) {
	h, s, base := newSaveHost(t)
	ctx := t.Context()
	h.mustDo(http.MethodPost, base+"/streams", `{"url":"https://x/song"}`)
	owner, err := h.db.UserByUsername(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	p, err := h.db.CreateLinkPlaylist(ctx, "Road trip", "https://x/playlist", nil, owner.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if r := h.owner.setFeature("downloads", false); r.code != http.StatusOK {
		t.Fatalf("turn off: status = %d, body %s", r.code, r.msg)
	}
	carol, _ := h.addUser("carol")
	for _, c := range []struct {
		who  string
		as   *client
		path string
		body string
	}{
		{"alice", h.owner, base + "/downloads", `{"url":"https://x/song"}`},
		{"alice", h.owner, base + "/now-playing/save", ""},
		{"alice", h.owner, fmt.Sprintf("/api/v1/playlists/%d/refresh", p.ID), ""},
		// The switch comes before the Permissions: carol holds none.
		{"carol", carol, base + "/downloads", `{"url":"https://x/song"}`},
		{"carol", carol, fmt.Sprintf("/api/v1/playlists/%d/refresh", p.ID), ""},
	} {
		res := c.as.do(http.MethodPost, c.path, c.body)
		if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), downloadsOff) {
			t.Errorf("%s POST %s: status = %d, body %s; want 409 with the reason", c.who, c.path, res.Code, res.Body)
		}
	}
	if a := s.got(); len(a) != 0 {
		t.Errorf("asked %q, want nothing", a)
	}

	// The Library and uploads go on.
	if code, _, body := h.owner.upload(upload{"own.mp3", "own audio"}); code != http.StatusCreated {
		t.Errorf("upload: status = %d, body %s", code, body)
	}
	if res := h.owner.do(http.MethodGet, "/api/v1/playlists", ""); res.Code != http.StatusOK {
		t.Errorf("Playlists: status = %d", res.Code)
	}
}

func TestADownloadStoppedBySwitchingDownloadingOffSaysWhy(t *testing.T) {
	h, _, base := newSaveHost(t)
	res := h.owner.do(http.MethodPost, base+"/downloads", `{"url":"https://x/stopped"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", res.Code, res.Body)
	}
	if got := decodeAs[savedBody](t, res); got.Added != 1 || got.Stopped != 2 || got.Reason != downloadsOff {
		t.Errorf("saved = %+v, want 1 added, 2 stopped and the reason", got)
	}
	res = h.owner.do(http.MethodPost, base+"/downloads", `{"url":"https://x/nothing"}`)
	if got := decodeAs[savedBody](t, res); res.Code != http.StatusOK || len(got.Tracks) != 0 || got.Failed != 1 || got.Stopped != 2 || got.Reason != downloadsOff {
		t.Errorf("nothing saved: status = %d, saved %+v; want 1 failed, 2 stopped and the reason", res.Code, got)
	}
	res = h.owner.do(http.MethodPost, base+"/downloads", `{"url":"https://x/off"}`)
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), downloadsOff) {
		t.Errorf("off before it started: status = %d, body %s; want 409 with the reason", res.Code, res.Body)
	}
}
