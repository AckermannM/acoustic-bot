// Package server is acoustic-bot's HTTP surface: the versioned API under
// /api/v1 and the web UI, which talks only to that API.
package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/blob"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/egress/wire"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/mail"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// Store is the database the API works on.
type Store interface {
	// Ping reports whether the database answers.
	Ping(ctx context.Context) error
	HasUsers(ctx context.Context) (bool, error)
	CreateFirstOwner(ctx context.Context, username, passwordHash string, now time.Time) (store.User, error)
	UserByUsername(ctx context.Context, username string) (store.User, error)
	CreateSession(ctx context.Context, userID int64, now, expires time.Time) (string, error)
	SessionUser(ctx context.Context, token string, now time.Time) (store.User, error)
	DeleteSession(ctx context.Context, token string) error

	Users(ctx context.Context) ([]store.User, error)
	User(ctx context.Context, id int64) (store.User, error)
	CreateUser(ctx context.Context, username, passwordHash string, now time.Time) (store.User, error)
	SetOwner(ctx context.Context, id int64, owner bool) error
	DeleteUser(ctx context.Context, id int64) error

	CreateLinkCode(ctx context.Context, userID int64, now time.Time) (string, time.Time, error)
	VoiceIdentities(ctx context.Context) ([]store.VoiceIdentity, error)
	UserVoiceIdentities(ctx context.Context, userID int64) ([]store.VoiceIdentity, error)
	LinkVoiceIdentity(ctx context.Context, userID int64, k voice.IdentityKey, now time.Time) (store.VoiceIdentity, error)
	UnlinkVoiceIdentity(ctx context.Context, userID, id int64) error

	CreateInvite(ctx context.Context, email string, by int64, now, expires time.Time) (store.Invite, string, error)
	Invites(ctx context.Context, now time.Time) ([]store.Invite, error)
	DeleteInvite(ctx context.Context, id int64) error
	AcceptInvite(ctx context.Context, token, username, passwordHash string, now time.Time) (store.User, error)

	UserEmail(ctx context.Context, userID int64, now time.Time) (store.Email, error)
	UserByEmail(ctx context.Context, email string) (store.User, error)
	StartEmailChange(ctx context.Context, userID int64, email string, now, expires time.Time) (string, error)
	ConfirmEmail(ctx context.Context, token string, now time.Time) (store.User, error)
	RemoveEmail(ctx context.Context, userID int64) error

	CreatePasswordReset(ctx context.Context, userID int64, kind store.ResetKind, now, expires time.Time) (string, error)
	ResetPassword(ctx context.Context, token, passwordHash string, now time.Time, refused ...store.ResetKind) (store.User, error)

	// Setting reads a Host setting into v, reporting false if it was
	// never saved.
	Setting(ctx context.Context, key store.SettingKey, v any) (bool, error)
	SetSetting(ctx context.Context, key store.SettingKey, v any) error
	DeleteSetting(ctx context.Context, key store.SettingKey) error
	// The Feature switches' saved choices.
	feature.Store

	Roles(ctx context.Context) ([]access.Role, error)
	CreateRole(ctx context.Context, name string, perms []access.Permission, now time.Time) (access.Role, error)
	UpdateRole(ctx context.Context, id int64, name string, perms []access.Permission) (access.Role, error)
	DeleteRole(ctx context.Context, id int64) error
	Grants(ctx context.Context) ([]access.Grant, error)
	CreateGrant(ctx context.Context, g access.Grant, now time.Time) (access.Grant, error)
	DeleteGrant(ctx context.Context, id int64) error
	// Policy returns every Role and Grant, for deciding Permissions.
	Policy(ctx context.Context) (access.Policy, error)

	CreateInstance(ctx context.Context, set store.InstanceSettings, id store.InstanceIdentity, now time.Time) (store.Instance, error)
	Instances(ctx context.Context) ([]store.Instance, error)
	Instance(ctx context.Context, id int64) (store.Instance, error)
	UpdateInstance(ctx context.Context, id int64, set store.InstanceSettings, newSecret *string) error
	SetInstanceConnected(ctx context.Context, id int64, connected bool) error
	SetInstanceVolume(ctx context.Context, id int64, volume int) error
	SetInstanceRepeat(ctx context.Context, id int64, mode store.RepeatMode) error
	SetInstanceShuffle(ctx context.Context, id int64, on bool) error
	DeleteInstance(ctx context.Context, id int64) error

	// Sounds returns every Sound, by name.
	Sounds(ctx context.Context) ([]store.Sound, error)
	CreateSound(ctx context.Context, blob, name string, duration time.Duration, addedBy int64, now time.Time) (store.Sound, error)
	Sound(ctx context.Context, id int64) (store.Sound, error)
	EditSound(ctx context.Context, id int64, name string, volume int) error
	DeleteSound(ctx context.Context, id int64) (store.Sound, bool, error)
	SoundMaxLength(ctx context.Context) (time.Duration, error)
	SoundCooldown(ctx context.Context) (time.Duration, error)
	SetSoundboardSettings(ctx context.Context, v store.SoundboardSettings) error

	CreateTrack(ctx context.Context, blob string, folder int64, meta store.TrackMeta, addedBy int64, now time.Time) (store.Track, error)
	Tracks(ctx context.Context) ([]store.Track, error)
	Track(ctx context.Context, id int64) (store.Track, error)
	// TrackOnBlobIn returns a Track on that blob in that folder, or
	// ErrNotFound.
	TrackOnBlobIn(ctx context.Context, blob string, folder int64) (store.Track, error)
	// SearchLibrary ranks the Library for query: every matching folder
	// and the best limit Tracks.
	SearchLibrary(ctx context.Context, query string, limit int) (store.LibraryHits, error)
	SetTrackTags(ctx context.Context, id int64, tags store.TrackTags) error
	MoveTrack(ctx context.Context, id, folder int64) error

	Folders(ctx context.Context) ([]store.Folder, error)
	Folder(ctx context.Context, id int64) (store.Folder, error)
	// FolderNamed returns the folder in parent with that name, ignoring
	// case, or ErrNotFound.
	FolderNamed(ctx context.Context, parent int64, name string) (store.Folder, error)
	CreateFolder(ctx context.Context, name string, parent, by int64, now time.Time) (store.Folder, error)
	RenameFolder(ctx context.Context, id int64, name string) error
	MoveFolder(ctx context.Context, id, parent int64) error
	CreateStation(ctx context.Context, name, url string, folder, addedBy int64, now time.Time) (store.Station, error)
	Station(ctx context.Context, id int64) (store.Station, error)
	SetStation(ctx context.Context, id int64, name, url string) error

	// FolderContents returns a folder, the folders it is in and what it
	// holds, or the top of the Library's for 0.
	FolderContents(ctx context.Context, id int64) (store.FolderContents, error)
	// MoveItems moves folders and Tracks into a folder, all or nothing,
	// and returns what moved and where from.
	MoveItems(ctx context.Context, items store.Items, target int64) (store.MovedItems, error)
	// DeleteItems deletes folders, with everything inside them, and
	// Tracks, all or nothing, once allow agrees to what would go.
	DeleteItems(ctx context.Context, items store.Items, allow func(store.Deletion) error) (store.Deletion, error)
	// WatchChanges hears which folders' contents change, and whether the
	// Sounds do.
	WatchChanges() *store.ChangeWatcher

	Playlists(ctx context.Context) ([]store.Playlist, error)
	PlaylistsWithTrack(ctx context.Context, trackID int64) ([]store.Playlist, error)
	Playlist(ctx context.Context, id int64) (store.Playlist, error)
	PlaylistTracks(ctx context.Context, id int64) ([]store.Track, error)
	CreatePlaylist(ctx context.Context, name string, trackIDs []int64, by int64, now time.Time) (store.Playlist, error)
	RenamePlaylist(ctx context.Context, id int64, name string) error
	SetPlaylistTracks(ctx context.Context, id int64, trackIDs []int64) error
	AppendToPlaylist(ctx context.Context, id int64, trackIDs []int64) error
	DeletePlaylist(ctx context.Context, id int64) error

	activity.Recorder
	// Activity returns up to limit entries of the activity log, newest
	// first, older than the entry with ID before unless that is 0.
	Activity(ctx context.Context, before int64, limit int) ([]activity.Entry, error)
	ActivityRetention(ctx context.Context) (days int, err error)
	SetActivityRetention(ctx context.Context, days int) error
	StreamCacheLimits(ctx context.Context) (store.StreamCacheLimits, error)
	SetStreamCacheLimits(ctx context.Context, l store.StreamCacheLimits) error
	LinkPlaylistMax(ctx context.Context) (int, error)
	SetLinkPlaylistMax(ctx context.Context, n int) error
	PruneActivity(ctx context.Context, now time.Time) error

	CreateEgressPairing(ctx context.Context, userID int64, name string, now time.Time) (string, time.Time, error)
	PairEgress(ctx context.Context, token string, now time.Time) (store.Egress, string, error)
	EgressByCredential(ctx context.Context, cred string) (store.Egress, error)
	Egress(ctx context.Context, id int64) (store.Egress, error)
	Egresses(ctx context.Context) ([]store.Egress, error)
	DeleteEgress(ctx context.Context, id int64) error
	EgressSeen(ctx context.Context, id int64, now time.Time) error
	AddEgressTraffic(ctx context.Context, id, up, down int64, now time.Time) error
	SetEgressPaused(ctx context.Context, id int64, paused bool) error
	ShareEgress(ctx context.Context, sh store.EgressShare) error
	UnshareEgress(ctx context.Context, egressID, userID int64) error
	EgressShares(ctx context.Context, egressID int64) ([]store.EgressShare, error)
	// UsableEgresses returns the Egresses a User paired or that are shared
	// with them, with their use since a time.
	UsableEgresses(ctx context.Context, userID int64, since time.Time) ([]store.EgressAccess, error)
	EgressUses(ctx context.Context, egressID int64) ([]store.EgressUse, error)

	// CreateAppGrant authorises a Companion App and returns its grant
	// with its token, shown once.
	CreateAppGrant(ctx context.Context, g store.AppGrant, now time.Time) (store.AppGrant, string, error)
	AppGrants(ctx context.Context, userID int64) ([]store.AppGrant, error)
	// AppGrantByToken returns the grant and User a token stands for, and
	// records its use.
	AppGrantByToken(ctx context.Context, token string, now time.Time) (store.AppGrant, store.User, error)
	DeleteAppGrant(ctx context.Context, userID, id int64) (store.AppGrant, error)
}

// Options configures the handler.
type Options struct {
	// Store is the Host's database.
	Store Store
	// Instances runs the Host's Instances.
	Instances *instance.Manager
	// Blobs holds the Library's audio.
	Blobs *blob.Store
	// Probe reads an uploaded file's tags and length; audio.Probe in
	// production.
	Probe func(ctx context.Context, path string) (audio.Info, error)
	// Cover reads the cover art in a Track's audio file; audio.Cover in
	// production.
	Cover func(ctx context.Context, path string) ([]byte, error)
	// Egresses holds the paired Egresses' tunnels and the proxy through
	// them. Its Traffic should go to Store.AddEgressTraffic.
	Egresses *egress.Hub
	// Routes picks the way out of yt-dlp jobs the API runs itself: the
	// Egress Test button's check.
	Routes egress.Routes
	// EgressCheck runs the Egress Test button's short yt-dlp check
	// through proxyURL, and says what it found; egress.Check in
	// production.
	EgressCheck func(ctx context.Context, proxyURL string) (string, error)
	// Jobs runs the web UI's link requests as Link jobs: Play and Queue
	// if it streams, Play & save if it saves. nil means the Host plays and
	// saves no links.
	Jobs *linkjobs.Jobs
	// Downloads saves Streams to the Library and refreshes Playlists;
	// nil means the Host saves no links.
	Downloads Downloads
	// Cookies keeps the YouTube cookies Owners may give yt-dlp; nil means
	// the Host keeps none.
	Cookies CookieJar
	// UI holds the built web UI, with index.html at its root.
	UI fs.FS
	// Version is the running release.
	Version string
	// SourceURL is the source-code link (AGPL-3.0 §13).
	SourceURL string
	// PublicURL is where people reach the web UI, without a trailing
	// slash. Links sent by email start with it; "" turns email off.
	PublicURL string
	// SMTP pre-fills the SMTP settings until an Owner saves their own.
	SMTP mail.Config
	// Mail sends email; nil turns email off.
	Mail mail.Sender
	// ImportReports is the directory the SinusBot importer saves its
	// reports in; empty means there are none.
	ImportReports string
	// YtDlp keeps yt-dlp current; Owners see and set it.
	YtDlp YtDlp
	// Features is what the environment forces, per Feature switch.
	Features feature.Overrides
	// Log is the server log, which warns of Host problems as they start
	// and records Feature switch changes; nil means slog.Default().
	Log *slog.Logger
	// Now is the time the Sound cooldown and device-code pairing count
	// by; nil means time.Now.
	Now func() time.Time
}

// New returns the root handler.
func New(o Options) http.Handler {
	return newHandler(o)
}

func newHandler(o Options, extra ...route) http.Handler {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	a := &api{
		o:               o,
		features:        feature.New(o.Store, o.Features),
		resetsPerClient: newRateLimit(20, time.Hour),
		resetsPerUser:   newRateLimit(3, time.Hour),
		lastProblems:    &lastProblems{},
		soundCooldown:   newCooldown(),

		pairings:             newPairings(),
		deviceCodesPerClient: newRateLimit(20, time.Hour),
		wrongUserCodes:       newRateLimit(10, 10*time.Minute),
	}
	// Problems that start with the Host are warned of now, and work
	// queued for a feature that is off is dropped.
	a.recheckProblems(context.Background())
	a.dropWorkOfFeaturesOff(context.Background())
	if o.YtDlp != nil {
		o.YtDlp.AfterUpdate(a.recheckProblems)
	}
	mux := http.NewServeMux()
	for _, rt := range append(a.routes(), extra...) {
		h := a.guard(rt)
		if changesSettings(rt.pattern) {
			h = a.rechecking(h)
		}
		mux.Handle(rt.pattern, h)
	}
	root := http.NewServeMux()
	// Refuse writes from other sites (CSRF), using Sec-Fetch-Site or Origin.
	root.Handle("/api/", http.NewCrossOriginProtection().Handler(jsonErrors(mux)))
	root.Handle("/", webUI(o.UI))
	return root
}

// api holds the /api/v1 endpoints.
type api struct {
	o Options
	// features answers whether a feature is on.
	features *feature.Switches
	// resetsPerClient and resetsPerUser limit password reset emails by
	// the client asking and by the User they go to.
	resetsPerClient *rateLimit
	resetsPerUser   *rateLimit
	// lastProblems has each Host problem warned of as it starts.
	lastProblems *lastProblems
	// soundCooldown holds when each User last started a Sound.
	soundCooldown *cooldown
	// pairings are the Companion Apps waiting to pair. Apps may ask for
	// so many device codes per client, and a User may type so many wrong
	// user codes.
	pairings             *pairings
	deviceCodesPerClient *rateLimit
	wrongUserCodes       *rateLimit
	// accessChanged wakes the events WebSockets when access may have
	// ended without anything else changing: a Companion App revoked, a
	// User deleted, a Feature switch turned. Each checks its caller again.
	accessChanged wakeup
}

// routes lists every /api/v1 endpoint with what it needs from the caller.
// There is no other way to add one, so none can skip the check. A route
// admits a Companion App's token only if its need declares the Scope
// that does (need.withScope); the PRD keeps Streams, downloads,
// Playlists, Queue removal, Library writes, settings and admin out.
func (a *api) routes() []route {
	return append([]route{
		{"GET /api/v1/health", public, a.health},
		{"GET /api/v1/about", public, a.about},
		{"GET /api/v1/setup", public, a.setupStatus},
		{"POST /api/v1/setup", public, a.setup},
		{"POST /api/v1/session", public, a.signIn},
		{"GET /api/v1/session", signedIn, a.session},
		{"DELETE /api/v1/session", public, a.signOut},
		{"POST /api/v1/session/link-code", signedIn, a.createLinkCode},
		{"GET /api/v1/session/voice-identities", signedIn, a.listOwnVoiceIdentities},
		{"DELETE /api/v1/session/voice-identities/{vid}", signedIn, a.unlinkOwnVoiceIdentity},
		{"PUT /api/v1/session/email", signedIn, a.setEmail},
		{"DELETE /api/v1/session/email", signedIn, a.removeEmail},
		{"POST /api/v1/email/confirm", public, a.confirmEmail},
		{"POST /api/v1/invites/accept", public, a.acceptInvite},
		{"POST /api/v1/password-reset", public, a.resetPassword},
		{"POST /api/v1/password-reset/email", public.when(feature.PasswordReset), a.emailPasswordReset},

		{"GET /api/v1/instances", signedIn.withScope(access.ScopePlaybackRead), a.listInstances},
		{"POST /api/v1/instances", requires(access.ManageInstances), a.createInstance},
		{"POST /api/v1/instances/check-account", requires(access.ManageInstances), a.checkAccount},
		{"GET /api/v1/instances/where-i-am", whereIAmNeed, a.getWhereIAm},
		{"GET /api/v1/instances/{id}", onInstance().withScope(access.ScopePlaybackRead), a.getInstance},
		{"PATCH /api/v1/instances/{id}", onInstance(access.InstanceSettings), a.editInstance},
		{"DELETE /api/v1/instances/{id}", requires(access.ManageInstances), a.deleteInstance},
		{"POST /api/v1/instances/{id}/connect", onInstance(access.InstanceConnect), a.connectInstance},
		{"POST /api/v1/instances/{id}/disconnect", onInstance(access.InstanceConnect), a.disconnectInstance},
		{"GET /api/v1/instances/{id}/channels", onInstance(access.InstanceConnect), a.instanceChannels},
		{"POST /api/v1/instances/{id}/move", onInstance(access.InstanceConnect), a.moveInstance},
		{"POST /api/v1/instances/{id}/play", onInstance(access.PlaybackControl), a.playOnInstance},
		{"POST /api/v1/instances/{id}/stop", onInstance(access.PlaybackControl), a.stopInstance},
		{"POST /api/v1/instances/{id}/volume", onInstance(access.PlaybackControl).withScope(access.ScopePlaybackControl), a.setInstanceVolume},
		{"POST /api/v1/instances/{id}/next", onInstance(access.PlaybackControl).withScope(access.ScopePlaybackControl), a.next},
		{"POST /api/v1/instances/{id}/previous", onInstance(access.PlaybackControl).withScope(access.ScopePlaybackControl), a.previous},
		{"POST /api/v1/instances/{id}/pause", onInstance(access.PlaybackControl).withScope(access.ScopePlaybackControl), a.pause},
		{"POST /api/v1/instances/{id}/resume", onInstance(access.PlaybackControl).withScope(access.ScopePlaybackControl), a.resume},
		{"POST /api/v1/instances/{id}/seek", onInstance(access.PlaybackControl).withScope(access.ScopePlaybackControl), a.seek},
		{"POST /api/v1/instances/{id}/playlist", onInstance(access.PlaybackControl), a.playPlaylist},
		// Playing a link starts playback, which needs control; going
		// through an Egress needs Stream from links.
		{"POST /api/v1/instances/{id}/streams", onInstanceAll(access.StreamFromLinks, access.PlaybackControl).when(feature.Streaming), a.streamLink},
		// Confirming a playlist a link request offered plays it the same
		// way; only whoever started the job may, which the handler checks.
		{"POST /api/v1/instances/{id}/streams/{job}/confirm", onInstanceAll(access.StreamFromLinks, access.PlaybackControl).when(feature.Streaming), a.confirmStream},
		// Play & save starts playback too.
		{"POST /api/v1/instances/{id}/downloads", onInstanceAll(access.DownloadToLibrary, access.PlaybackControl).when(feature.Downloads), a.downloadLink},
		{"POST /api/v1/instances/{id}/downloads/{job}/confirm", onInstanceAll(access.DownloadToLibrary, access.PlaybackControl).when(feature.Downloads), a.confirmSave},
		// Cancelling needs nothing more than having started the job, or
		// being an Owner, which the handler checks.
		{"POST /api/v1/link-jobs/{id}/cancel", signedIn, a.cancelLinkJob},
		{"POST /api/v1/instances/{id}/now-playing/save", onInstance(access.DownloadToLibrary).when(feature.Downloads), a.saveNowPlaying},
		{"PUT /api/v1/instances/{id}/repeat", onInstance(access.PlaybackControl).withScope(access.ScopePlaybackControl), a.setRepeat},
		{"PUT /api/v1/instances/{id}/shuffle", onInstance(access.PlaybackControl), a.setShuffle},
		{"POST /api/v1/instances/{id}/queue", onInstance(access.PlaybackControl).withScope(access.ScopePlaybackControl), a.enqueue},
		{"POST /api/v1/instances/{id}/queue/front", onInstance(access.PlaybackControl).withScope(access.ScopePlaybackControl), a.enqueueFront},
		{"DELETE /api/v1/instances/{id}/queue", onInstance(access.PlaybackControl), a.clearQueue},
		{"DELETE /api/v1/instances/{id}/queue/{item}", onInstance(access.PlaybackControl), a.removeFromQueue},
		{"POST /api/v1/instances/{id}/queue/{item}/move", onInstance(access.PlaybackControl), a.moveInQueue},
		{"GET /api/v1/events", eventsNeed, a.events},

		{"GET /api/v1/tracks", requires(access.LibraryView), a.listTracks},
		{"GET /api/v1/search", requires(access.LibraryView), a.search},
		{"POST /api/v1/tracks", requires(access.LibraryAdd), a.uploadTracks},
		{"PATCH /api/v1/tracks/{id}", requires(access.LibraryEditOwn, access.LibraryEditAny, access.LibraryFolders), a.editTrack},
		{"DELETE /api/v1/tracks/{id}", requires(access.LibraryDeleteOwn, access.LibraryDeleteAny), a.deleteTrack},
		{"GET /api/v1/tracks/{id}/cover", requires(access.LibraryView), a.trackCover},
		{"POST /api/v1/stations", requires(access.LibraryAdd), a.createStation},
		{"PATCH /api/v1/stations/{id}", requires(access.LibraryEditOwn, access.LibraryEditAny, access.LibraryFolders), a.editStation},
		{"DELETE /api/v1/stations/{id}", requires(access.LibraryDeleteOwn, access.LibraryDeleteAny), a.deleteStation},
		{"GET /api/v1/library", requires(access.LibraryView), a.folderContents},
		{"GET /api/v1/folders", requires(access.LibraryView), a.listFolders},
		{"POST /api/v1/folders", requires(access.LibraryFolders), a.createFolder},
		{"PATCH /api/v1/folders/{id}", requires(access.LibraryFolders), a.editFolder},
		{"DELETE /api/v1/folders/{id}", requires(access.LibraryFolders), a.deleteFolder},
		{"POST /api/v1/library/move", requires(access.LibraryFolders), a.moveItems},
		{"POST /api/v1/library/delete", requires(access.LibraryDeleteOwn, access.LibraryDeleteAny, access.LibraryFolders), a.deleteItems},
		{"GET /api/v1/playlists", requires(access.LibraryView), a.listPlaylists},
		{"POST /api/v1/playlists", requires(access.PlaylistsCreate), a.createPlaylist},
		{"GET /api/v1/playlists/{id}", requires(access.LibraryView), a.getPlaylist},
		{"PATCH /api/v1/playlists/{id}", requires(access.PlaylistsEditOwn, access.PlaylistsEditAny), a.editPlaylist},
		{"POST /api/v1/playlists/{id}/tracks", requires(access.PlaylistsEditOwn, access.PlaylistsEditAny), a.addToPlaylist},
		{"POST /api/v1/playlists/{id}/refresh", requires(access.DownloadToLibrary).when(feature.Downloads), a.refreshPlaylist},
		{"DELETE /api/v1/playlists/{id}", requires(access.PlaylistsDeleteOwn, access.PlaylistsDeleteAny), a.deletePlaylist},

		{"GET /api/v1/sounds", listSoundsNeed.withScope(access.ScopeSoundsRead), a.listSounds},
		{"POST /api/v1/sounds/{id}/play", soundControlNeed.withScope(access.ScopeSoundsPlay), a.playSound},
		{"POST /api/v1/sounds/stop", soundControlNeed.withScope(access.ScopeSoundsPlay), a.stopSound},
		{"POST /api/v1/sounds", manageSoundsNeed, a.uploadSounds},
		{"PATCH /api/v1/sounds/{id}", manageSoundsNeed, a.editSound},
		{"DELETE /api/v1/sounds/{id}", manageSoundsNeed, a.deleteSound},

		{"GET /api/v1/apps", myAppsNeed, a.listApps},
		{"POST /api/v1/apps", personalTokenNeed, a.createPersonalToken},
		{"DELETE /api/v1/apps/{id}", myAppsNeed, a.revokeApp},
		{"POST /api/v1/apps/device-codes", deviceCodeNeed, a.requestDeviceCode},
		{"POST /api/v1/apps/device-codes/token", deviceCodeNeed, a.pollDeviceCode},
		{"GET /api/v1/apps/device-codes/{userCode}", approvePairsNeed, a.showPairing},
		{"POST /api/v1/apps/device-codes/{userCode}/approve", approvePairsNeed, a.approvePairing},
		{"POST /api/v1/apps/device-codes/{userCode}/deny", approvePairsNeed, a.denyPairing},

		{"GET /api/v1/settings/smtp", ownerOnly, a.getSMTP},
		{"PUT /api/v1/settings/smtp", ownerOnly, a.putSMTP},
		{"DELETE /api/v1/settings/smtp", ownerOnly, a.deleteSMTP},
		{"POST /api/v1/settings/smtp/test", ownerOnly, a.testSMTP},
		{"GET /api/v1/settings/ytdlp", ownerOnly, a.getYtDlp},
		{"PUT /api/v1/settings/ytdlp", ownerOnly, a.putYtDlp},
		{"GET /api/v1/settings/features", requires(access.EditHostSettings), a.listFeatures},
		{"PUT /api/v1/settings/features/{key}", requires(access.EditHostSettings), a.setFeature},
		{"GET /api/v1/settings/problems", requires(access.EditHostSettings), a.listProblems},
		{"GET /api/v1/settings/ytdlp/cookies", ownerOnly, a.getCookies},
		{"PUT /api/v1/settings/ytdlp/cookies", ownerOnly, a.putCookies},
		{"DELETE /api/v1/settings/ytdlp/cookies", ownerOnly, a.deleteCookies},

		{"GET /api/v1/permissions", signedIn, a.listPermissions},
		{"GET /api/v1/users", requires(access.ManageUsers, access.ManageRoles), a.listUsers},
		{"POST /api/v1/users", requires(access.ManageUsers), a.createUser},
		{"PATCH /api/v1/users/{id}", requires(access.ManageUsers), a.editUser},
		{"DELETE /api/v1/users/{id}", requires(access.ManageUsers), a.deleteUser},
		{"POST /api/v1/users/{id}/voice-identities", requires(access.ManageUsers), a.linkVoiceIdentity},
		{"DELETE /api/v1/users/{id}/voice-identities/{vid}", requires(access.ManageUsers), a.unlinkVoiceIdentity},
		{"POST /api/v1/users/{id}/password-reset", requires(access.ManageUsers), a.issuePasswordReset},
		{"GET /api/v1/invites", requires(access.ManageUsers), a.listInvites},
		{"POST /api/v1/invites", requires(access.ManageUsers), a.createInvite},
		{"DELETE /api/v1/invites/{id}", requires(access.ManageUsers), a.deleteInvite},
		{"GET /api/v1/roles", requires(access.ManageRoles), a.listRoles},
		{"POST /api/v1/roles", requires(access.ManageRoles), a.createRole},
		{"PATCH /api/v1/roles/{id}", requires(access.ManageRoles), a.editRole},
		{"DELETE /api/v1/roles/{id}", requires(access.ManageRoles), a.deleteRole},
		{"GET /api/v1/grants", requires(access.ManageRoles), a.listGrants},
		{"POST /api/v1/grants", requires(access.ManageRoles), a.createGrant},
		{"DELETE /api/v1/grants/{id}", requires(access.ManageRoles), a.deleteGrant},
		{"GET /api/v1/activity", requires(access.ManageUsers), a.listActivity},

		{"GET /api/v1/egresses", signedIn.when(feature.Egress), a.listEgresses},
		{"POST /api/v1/egresses/pairings", requires(access.PairEgress).when(feature.Egress), a.createEgressPairing},
		{"PATCH /api/v1/egresses/{id}", signedIn.when(feature.Egress), a.editEgress},
		{"DELETE /api/v1/egresses/{id}", signedIn.when(feature.Egress), a.revokeEgress},
		{"GET /api/v1/egresses/{id}/shares", signedIn.when(feature.Egress), a.listEgressShares},
		{"POST /api/v1/egresses/{id}/shares", signedIn.when(feature.Egress), a.shareEgress},
		{"DELETE /api/v1/egresses/{id}/shares/{user}", signedIn.when(feature.Egress), a.unshareEgress},
		{"GET /api/v1/egresses/{id}/uses", signedIn.when(feature.Egress), a.listEgressUses},
		{"POST /api/v1/egresses/{id}/test", signedIn.when(feature.Egress), a.testEgress},
		// Called by an Egress, which proves itself with its pairing token
		// or its credential instead of a session. While Egresses are off
		// the 409 keeps it trying, where a 401 would make it give up.
		{"POST " + wire.PairPath, public.when(feature.Egress), a.pairEgress},
		{"GET " + wire.TunnelPath, byEgress.when(feature.Egress), a.egressTunnel},
		{"GET /api/v1/imports/sinusbot/last", signedIn, a.lastImportReport},
	}, a.hostSettings()...)
}

func (a *api) health(w http.ResponseWriter, r *http.Request, _ *caller) {
	if err := a.o.Store.Ping(r.Context()); err != nil {
		slog.WarnContext(r.Context(), "health check: database unavailable", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *api) about(w http.ResponseWriter, r *http.Request, _ *caller) {
	email, err := a.emailEnabled(r.Context())
	if err != nil {
		a.o.Log.WarnContext(r.Context(), "read SMTP settings", "err", err)
	}
	features := a.switchStates(r.Context())
	resetByEmail := features[feature.Get(feature.PasswordReset).Key].On
	writeJSON(w, http.StatusOK, about{
		Name:         "acoustic-bot",
		Version:      a.o.Version,
		Licence:      "AGPL-3.0-or-later",
		SourceURL:    a.o.SourceURL,
		EmailEnabled: email,

		PasswordResetByEmail: email && resetByEmail,
		Features:             features,
	})
}

// jsonErrors answers requests that api has no route for with a JSON error
// instead of ServeMux's plain-text 404 or 405.
func jsonErrors(api *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := api.Handler(r); pattern != "" {
			api.ServeHTTP(w, r)
			return
		}
		// Let the mux decide between 404 and 405 (and set Allow), then
		// replace its body.
		probe := &statusProbe{header: http.Header{}}
		api.ServeHTTP(probe, r)
		if allow := probe.header.Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		if probe.status == 0 {
			probe.status = http.StatusNotFound
		}
		writeError(w, probe.status, http.StatusText(probe.status))
	})
}

type statusProbe struct {
	header http.Header
	status int
}

func (p *statusProbe) Header() http.Header         { return p.header }
func (p *statusProbe) Write(b []byte) (int, error) { return len(b), nil }
func (p *statusProbe) WriteHeader(status int)      { p.status = status }

// apiError is an error answer: a sentence fit to show the User and, for
// a refusal an app may act on, a stable code.
type apiError struct {
	Error string      `json:"error"`
	Code  refusalCode `json:"code,omitempty"`
	// Feature is the key of the Feature switch that is off, with
	// codeFeatureOff.
	Feature string `json:"feature,omitempty"`
}

type about struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Licence   string `json:"licence"`
	SourceURL string `json:"sourceUrl"`
	// EmailEnabled tells the web UI whether to offer its email features.
	EmailEnabled bool `json:"emailEnabled"`
	// PasswordResetByEmail tells the web UI whether to offer "Forgot your
	// password?" by email: its Feature switch is on and the Host can send
	// email.
	PasswordResetByEmail bool `json:"passwordResetByEmail"`
	// Features tells the web UI about every Feature switch, by key, so it
	// hides what is off and says why.
	Features map[string]switchState `json:"features"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

// refusalCode names a refusal in a way an app can rely on, unlike its
// sentence. docs/companion-app-api.md lists them: they are part of the
// API, so a code once given keeps its meaning.
type refusalCode string

// The refusal codes.
const (
	// codeNotWhereIAm: "where I am" found no Instance.
	codeNotWhereIAm refusalCode = "not-where-i-am"
	// codeNotInThatChannel: a Sound was played on a named Instance whose
	// channel holds none of the User's linked Voice identities.
	codeNotInThatChannel refusalCode = "not-in-that-channel"
	// codeInstanceOffline: the Instance isn't connected.
	codeInstanceOffline refusalCode = "instance-offline"
	// codeNothingPlaying, codeNothingPaused, codeNotSeekable and
	// codeNothingBefore: the Instance's playback refused a control.
	codeNothingPlaying refusalCode = "nothing-playing"
	codeNothingPaused  refusalCode = "nothing-paused"
	codeNotSeekable    refusalCode = "not-seekable"
	codeNothingBefore  refusalCode = "nothing-before"
	// codeFeatureOff: a Feature switch is off; the answer's feature names
	// it.
	codeFeatureOff refusalCode = "feature-off"
	// codeSoundCooldown: the User's cooldown between Sounds applies.
	codeSoundCooldown refusalCode = "sound-cooldown"
	// codeLinkJobCancelled: the request's Link job was cancelled while
	// it waited. Companion Apps never get it: they can't play links.
	codeLinkJobCancelled refusalCode = "link-job-cancelled"
	// codeAlreadySaving: another playlist save of the User's runs; the
	// answer names it. The offer waits on, to be confirmed later.
	codeAlreadySaving refusalCode = "already-saving"
)

// writeRefusal answers status with the sentence msg and the code.
func writeRefusal(w http.ResponseWriter, status int, code refusalCode, msg string) {
	writeJSON(w, status, apiError{Error: msg, Code: code})
}

// writeFeatureOff answers 409 for the Feature switch id, which is off,
// with the reason.
func (a *api) writeFeatureOff(w http.ResponseWriter, id feature.ID) {
	writeJSON(w, http.StatusConflict, apiError{Error: a.features.Reason(id), Code: codeFeatureOff, Feature: feature.Get(id).Key})
}
