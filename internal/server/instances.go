package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// disconnectTimeout bounds how long a request waits for an Instance to
// leave its Voice server.
const disconnectTimeout = 10 * time.Second

// instanceInfo is an Instance as the API shows it. Passwords and the
// identity's secret, such as a bot token, never leave the Host: the API says
// only whether a password is set, and shows the identity's public UID or
// user ID.
type instanceInfo struct {
	ID int64 `json:"id"`
	// Platform is the Voice platform: "teamspeak3" or "fluxer".
	Platform voice.PlatformID `json:"platform"`
	// CommunityID is the community it belongs to; "" on a Voice platform
	// without communities.
	CommunityID        string `json:"communityId"`
	Name               string `json:"name"`
	Nickname           string `json:"nickname"`
	ServerAddress      string `json:"serverAddress"`
	HasServerPassword  bool   `json:"hasServerPassword"`
	Channel            string `json:"channel"`
	ChannelID          string `json:"channelId"`
	HasChannelPassword bool   `json:"hasChannelPassword"`
	Identity           string `json:"identity"`
	Connected          bool   `json:"connected"`
	Volume             int    `json:"volume"`
	CommandPrefix      string `json:"commandPrefix"`
	// NowPlayingInChat and NowPlayingInDescription say whether a Track
	// that starts is announced in chat and shown in the Instance's
	// description.
	NowPlayingInChat        bool `json:"nowPlayingInChat"`
	NowPlayingInDescription bool `json:"nowPlayingInDescription"`
	// Repeat is what it repeats: nothing, the Track that plays or its
	// Playlist. Shuffle is whether it plays Playlists in a random order.
	Repeat  store.RepeatMode `json:"repeat"`
	Shuffle bool             `json:"shuffle"`
	// IdleSource plays when it has nothing to play, StartupSource when it
	// connects; null for nothing.
	IdleSource    *sourceRef `json:"idleSource"`
	StartupSource *sourceRef `json:"startupSource"`
	// TalkDuckVolume and SoundDuckVolume are the volumes music plays at
	// while others talk and while a Sound plays, in percent of its volume.
	TalkDuckVolume  int `json:"talkDuckVolume"`
	SoundDuckVolume int `json:"soundDuckVolume"`
	// AloneMode is what it does while alone in its channel: "off", "mute"
	// or "stop".
	AloneMode store.AloneMode `json:"aloneMode"`
	// FollowUID is the UID, on the Instance's Voice server, of whose channel
	// it follows, on Fluxer the user ID; "" for nobody.
	FollowUID string `json:"followUid"`
	// RememberChannel makes a channel it is moved to its channel.
	RememberChannel bool `json:"rememberChannel"`
	// ReturnAfterKick makes it reconnect after a server kick.
	ReturnAfterKick bool            `json:"returnAfterKick"`
	Status          instance.Status `json:"status"`
	// Permissions are what the caller may do on this Instance.
	Permissions []access.Permission `json:"permissions"`
	// YouAreHere is whether the Instance's channel holds one of the
	// caller's linked Voice identities: a Sound plays only there. It says
	// nothing of anyone else.
	YouAreHere bool `json:"youAreHere"`
}

func (a *api) instanceInfo(in store.Instance, c *caller) instanceInfo {
	st := a.o.Instances.Status(in.ID)
	// The Host keeps repeat and shuffle; the Manager learns them only when
	// the Instance connects.
	st.Repeat, st.Shuffle = in.Repeat, in.Shuffle
	return instanceInfo{
		ID:                      in.ID,
		Platform:                in.Identity.Platform,
		CommunityID:             in.Identity.Community,
		Name:                    in.Settings.Name,
		Nickname:                in.Settings.Nickname,
		ServerAddress:           in.Settings.ServerAddress,
		HasServerPassword:       in.Settings.ServerPassword != "",
		Channel:                 in.Settings.Channel,
		ChannelID:               in.Settings.ChannelID,
		HasChannelPassword:      in.Settings.ChannelPassword != "",
		Identity:                in.Identity.Public,
		Connected:               in.Connected,
		Volume:                  in.Volume,
		CommandPrefix:           in.Settings.CommandPrefix,
		NowPlayingInChat:        in.Settings.NowPlayingInChat,
		NowPlayingInDescription: in.Settings.NowPlayingInDescription,
		Repeat:                  in.Repeat,
		Shuffle:                 in.Shuffle,
		IdleSource:              newSourceRef(in.Settings.IdleSource),
		StartupSource:           newSourceRef(in.Settings.StartupSource),
		TalkDuckVolume:          in.Settings.TalkDuckVolume,
		SoundDuckVolume:         in.Settings.SoundDuckVolume,
		AloneMode:               in.Settings.AloneMode,
		FollowUID:               in.Settings.FollowUID,
		RememberChannel:         in.Settings.RememberChannel,
		ReturnAfterKick:         in.Settings.ReturnAfterKick,
		Status:                  st,
		Permissions:             c.on(in).List(),
		YouAreHere:              a.isHere(c, in.ID),
	}
}

// instanceEdit is a request body for creating or editing an Instance. A
// field left out keeps its value; for a password, "" clears it.
type instanceEdit struct {
	// Platform is the Voice platform to create the Instance on, TeamSpeak 3
	// if left out. It can't be changed afterwards.
	Platform *voice.PlatformID `json:"platform"`
	// Token and CommunityID are the bot account and the community of a new
	// Instance, on a Voice platform that has them. An existing one takes only
	// a new token of the same account.
	Token       *string `json:"token"`
	CommunityID *string `json:"communityId"`

	Name            *string `json:"name"`
	Nickname        *string `json:"nickname"`
	ServerAddress   *string `json:"serverAddress"`
	ServerPassword  *string `json:"serverPassword"`
	Channel         *string `json:"channel"`
	ChannelID       *string `json:"channelId"`
	ChannelPassword *string `json:"channelPassword"`
	CommandPrefix   *string `json:"commandPrefix"`

	NowPlayingInChat        *bool `json:"nowPlayingInChat"`
	NowPlayingInDescription *bool `json:"nowPlayingInDescription"`

	IdleSource    optionalSource `json:"idleSource"`
	StartupSource optionalSource `json:"startupSource"`

	TalkDuckVolume  *int             `json:"talkDuckVolume"`
	SoundDuckVolume *int             `json:"soundDuckVolume"`
	AloneMode       *store.AloneMode `json:"aloneMode"`
	FollowUID       *string          `json:"followUid"`
	RememberChannel *bool            `json:"rememberChannel"`
	ReturnAfterKick *bool            `json:"returnAfterKick"`
}

func (e instanceEdit) apply(set store.InstanceSettings) store.InstanceSettings {
	for _, f := range []struct {
		src *string
		dst *string
	}{
		{e.Name, &set.Name},
		{e.Nickname, &set.Nickname},
		{e.ServerAddress, &set.ServerAddress},
		{e.ServerPassword, &set.ServerPassword},
		{e.Channel, &set.Channel},
		{e.ChannelID, &set.ChannelID},
		{e.ChannelPassword, &set.ChannelPassword},
		{e.CommandPrefix, &set.CommandPrefix},
		{e.FollowUID, &set.FollowUID},
	} {
		if f.src != nil {
			*f.dst = *f.src
		}
	}
	for _, f := range []struct {
		src *bool
		dst *bool
	}{
		{e.NowPlayingInChat, &set.NowPlayingInChat},
		{e.NowPlayingInDescription, &set.NowPlayingInDescription},
		{e.RememberChannel, &set.RememberChannel},
		{e.ReturnAfterKick, &set.ReturnAfterKick},
	} {
		if f.src != nil {
			*f.dst = *f.src
		}
	}
	if e.TalkDuckVolume != nil {
		set.TalkDuckVolume = *e.TalkDuckVolume
	}
	if e.SoundDuckVolume != nil {
		set.SoundDuckVolume = *e.SoundDuckVolume
	}
	if e.AloneMode != nil {
		set.AloneMode = *e.AloneMode
	}
	if e.IdleSource.set {
		set.IdleSource = e.IdleSource.src
	}
	if e.StartupSource.set {
		set.StartupSource = e.StartupSource.src
	}
	set.Name = strings.TrimSpace(set.Name)
	set.Nickname = strings.TrimSpace(set.Nickname)
	set.ServerAddress = strings.TrimSpace(set.ServerAddress)
	set.Channel = strings.Trim(strings.TrimSpace(set.Channel), "/")
	set.ChannelID = strings.TrimSpace(set.ChannelID)
	set.FollowUID = strings.TrimSpace(set.FollowUID)
	return set
}

// newInstanceSettings are a new Instance's settings before the request's.
var newInstanceSettings = store.InstanceSettings{
	CommandPrefix:   DefaultCommandPrefix,
	TalkDuckVolume:  store.DefaultTalkDuckVolume,
	SoundDuckVolume: store.DefaultSoundDuckVolume,
	AloneMode:       store.AloneOff,
	ReturnAfterKick: true,
}

// DefaultCommandPrefix starts chat commands on a new Instance.
const DefaultCommandPrefix = "!"

// maxPrefixLen bounds the command prefix.
const maxPrefixLen = 8

var channelIDPattern = regexp.MustCompile(`^[0-9]{1,20}$`)

// validateInstance returns what is wrong with set for an Instance on
// platform, in words for the User, or "".
func validateInstance(platform voice.PlatformID, set store.InstanceSettings) string {
	n := utf8.RuneCountInString
	switch {
	case set.Name == "" || n(set.Name) > 64:
		return "A name is 1 to 64 characters."
	case n(set.Nickname) < 3 || n(set.Nickname) > 30:
		return "A nickname is 3 to 30 characters."
	case platform.Properties().BotAccounts && (set.ChannelID == "" || set.Channel != ""):
		return "Pick a voice channel, by its ID."
	case set.ServerAddress == "" || len(set.ServerAddress) > 255 || strings.ContainsFunc(set.ServerAddress, unicode.IsSpace):
		if platform.Properties().BotAccounts {
			return noInstallationMsg(platform)
		}
		return "Give the Voice server's address, such as ts.example.org or ts.example.org:9987."
	case set.Channel != "" && set.ChannelID != "":
		return "Give the channel by path or by ID, not both."
	case set.ChannelID != "" && !channelIDPattern.MatchString(set.ChannelID):
		return "A channel ID is a number."
	case set.CommandPrefix == "" || n(set.CommandPrefix) > maxPrefixLen || strings.ContainsFunc(set.CommandPrefix, unicode.IsSpace):
		return fmt.Sprintf("A command prefix is 1 to %d characters, without spaces.", maxPrefixLen)
	case len(set.Channel) > 255 || len(set.ServerPassword) > 255 || len(set.ChannelPassword) > 255:
		return "A channel or password is at most 255 bytes."
	case (set.ServerPassword != "" || set.ChannelPassword != "") && !platform.Properties().Passwords:
		return noPasswordsMsg(platform)
	case set.TalkDuckVolume < 0 || set.TalkDuckVolume > 100 || set.SoundDuckVolume < 0 || set.SoundDuckVolume > 100:
		return "A duck volume is 0 to 100."
	case !set.AloneMode.Valid():
		return `Alone mode is "off", "mute" or "stop".`
	case len(set.FollowUID) > 255:
		return "The Voice identity to follow is at most 255 bytes."
	case set.FollowUID != "" && platform.Properties().Installations && !accountIDPattern.MatchString(set.FollowUID):
		return "To follow someone on " + platform.Properties().Name + ", give their user ID, which is a number."
	}
	return ""
}

// noPasswordsMsg refuses a password on a platform that has none.
func noPasswordsMsg(platform voice.PlatformID) string {
	return platform.Properties().Name + " has no Voice server or channel passwords."
}

func readInstanceEdit(w http.ResponseWriter, r *http.Request) (instanceEdit, bool) {
	var e instanceEdit
	ok := readJSON(w, r, &e, "Send a JSON object with the Instance's settings. "+
		`An idle or startup source is {"trackId": …}, {"playlistId": …} or null.`)
	return e, ok
}

// optionalSource is an idle or startup source in a request body: left out,
// null for nothing, or {"trackId": …} or {"playlistId": …}.
type optionalSource struct {
	set bool
	src store.Source
}

func (o *optionalSource) UnmarshalJSON(b []byte) error {
	o.set = true
	if string(b) == "null" {
		return nil
	}
	var ref sourceRef
	if err := json.Unmarshal(b, &ref); err != nil {
		return err
	}
	if (ref.TrackID > 0) == (ref.PlaylistID > 0) || ref.TrackID < 0 || ref.PlaylistID < 0 {
		return errors.New("a source is one Track or one Playlist")
	}
	o.src = store.Source{Track: ref.TrackID, Playlist: ref.PlaylistID}
	return nil
}

// sourcesExist answers 404 if a source set names a Track or Playlist that
// doesn't exist.
func (a *api) sourcesExist(w http.ResponseWriter, r *http.Request, set store.InstanceSettings) bool {
	for _, src := range []store.Source{set.IdleSource, set.StartupSource} {
		var err error
		switch {
		case src.Track != 0:
			_, err = a.o.Store.Track(r.Context(), src.Track)
		case src.Playlist != 0:
			_, err = a.o.Store.Playlist(r.Context(), src.Playlist)
		}
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "No such Track or Playlist for the idle or startup source.")
			return false
		}
		if err != nil {
			internalError(w, r, "look up an idle or startup source", err)
			return false
		}
	}
	return true
}

func noSuchInstance(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "No such Instance.")
}

// notConnectedMsg is what a 409 for an Instance that isn't connected says.
const notConnectedMsg = "The Instance isn't connected."

func notConnected(w http.ResponseWriter) {
	writeRefusal(w, http.StatusConflict, codeInstanceOffline, notConnectedMsg)
}

// readJSON decodes a small JSON request body into v, or answers 400 with
// hint.
func readJSON(w http.ResponseWriter, r *http.Request, v any, hint string) bool {
	return readJSONUpTo(w, r, v, hint, maxBodyBytes)
}

// readJSONUpTo is readJSON for a body of up to limit bytes.
func readJSONUpTo(w http.ResponseWriter, r *http.Request, v any, hint string, limit int64) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, hint)
		return false
	}
	return true
}

// pathInstance returns the Instance the path's {id} names, or
// store.ErrNotFound.
func (a *api) pathInstance(r *http.Request) (store.Instance, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return store.Instance{}, store.ErrNotFound
	}
	return a.o.Store.Instance(r.Context(), id)
}

// loadInstance returns the Instance the path names, or answers 404.
func (a *api) loadInstance(w http.ResponseWriter, r *http.Request) (store.Instance, bool) {
	in, err := a.pathInstance(r)
	if errors.Is(err, store.ErrNotFound) {
		noSuchInstance(w)
		return store.Instance{}, false
	}
	if err != nil {
		internalError(w, r, "look up Instance", err)
		return store.Instance{}, false
	}
	return in, true
}

func (a *api) listInstances(w http.ResponseWriter, r *http.Request, c *caller) {
	all, err := a.o.Store.Instances(r.Context())
	if err != nil {
		internalError(w, r, "list Instances", err)
		return
	}
	out := make([]instanceInfo, 0, len(all))
	for _, in := range all {
		if c.mayUse(in.ID) {
			out = append(out, a.instanceInfo(in, c))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// whereIAmNeed admits a session, or an app with either playback Scope:
// getWhereIAm then checks the one its purpose needs.
var whereIAmNeed = signedIn.withScope(access.ScopePlaybackRead, access.ScopePlaybackControl)

// whereIAmPurpose is what the caller will do on the Instance "where I
// am": the ?for= of getWhereIAm.
type whereIAmPurpose struct {
	// scope is what an app needs for it.
	scope access.Scope
	// need is what the caller needs on a candidate Instance.
	need need
}

// whereIAmPurposes are the values of ?for=. Reading an Instance needs no
// Permission, only that the caller may use it.
var whereIAmPurposes = map[string]whereIAmPurpose{
	"read":    {access.ScopePlaybackRead, onInstance()},
	"control": {access.ScopePlaybackControl, onInstance(access.PlaybackControl)},
}

// getWhereIAm answers the Instance "where I am" (see whereIAm), as
// getInstance shows it, among the ones c may use for the purpose ?for=
// names: "read" (the default) or "control", which needs control playback
// there. The playback routes name their Instance in the path, so an app
// that controls playback "where I am" (a Stream Deck's Skip key, say)
// looks it up here first.
func (a *api) getWhereIAm(w http.ResponseWriter, r *http.Request, c *caller) {
	name := r.URL.Query().Get("for")
	if name == "" {
		name = "read"
	}
	p, ok := whereIAmPurposes[name]
	if !ok {
		writeError(w, http.StatusBadRequest, `Set for to "read" or "control".`)
		return
	}
	if !c.app.Allows(p.scope) {
		writeError(w, http.StatusForbidden, appRefusal([]access.Scope{p.scope}))
		return
	}
	in, ok := a.whereIAm(w, r, c, p.need)
	if ok {
		writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
	}
}

// notWhereIAmMessage refuses a "where I am" request that finds no Instance.
const notWhereIAmMessage = "You aren't in a channel with an Instance you may use."

// whereIAm returns the Instance "where I am": of the connected Instances
// in a channel with one of c's linked Voice identities, the one with the
// lowest ID that c may use and where c meets n (see caller.mayAt). With
// none it answers 409. It serves both this route and a Sound played or
// stopped "where I am".
func (a *api) whereIAm(w http.ResponseWriter, r *http.Request, c *caller, n need) (store.Instance, bool) {
	for _, id := range a.o.Instances.Where(c.voiceIdentities) {
		in, err := a.o.Store.Instance(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			internalError(w, r, "look up Instance", err)
			return store.Instance{}, false
		}
		if c.mayAt(n, in) {
			return in, true
		}
	}
	writeRefusal(w, http.StatusConflict, codeNotWhereIAm, notWhereIAmMessage)
	return store.Instance{}, false
}

// isHere reports whether the channel of the Instance id holds one of c's
// linked Voice identities.
func (a *api) isHere(c *caller, id int64) bool {
	return slices.Contains(a.o.Instances.Where(c.voiceIdentities), id)
}

func (a *api) getInstance(w http.ResponseWriter, r *http.Request, c *caller) {
	if in, ok := a.loadInstance(w, r); ok {
		writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
	}
}

// createInstance adds an Instance, on TeamSpeak 3 unless the request names
// another Voice platform: with a freshly generated identity, or with the bot
// account whose token the request holds.
func (a *api) createInstance(w http.ResponseWriter, r *http.Request, c *caller) {
	e, ok := readInstanceEdit(w, r)
	if !ok {
		return
	}
	platform := voice.TeamSpeak3
	if e.Platform != nil {
		platform = *e.Platform
	}
	if !a.o.Instances.Supports(platform) {
		writeError(w, http.StatusBadRequest, "This Host has no such Voice platform.")
		return
	}
	if msg := refuseAccountFields(platform, e); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	set := e.apply(newInstanceSettings)
	if msg := validateInstance(platform, set); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if !a.sourcesExist(w, r, set) {
		return
	}
	var id store.InstanceIdentity
	if platform.Properties().BotAccounts {
		if id, set.ServerAddress, ok = a.accountIdentity(w, r, platform, e, set); !ok {
			return
		}
	} else {
		made, err := a.o.Instances.NewIdentity(r.Context(), platform)
		if err != nil {
			internalError(w, r, "generate identity", err)
			return
		}
		id = store.InstanceIdentity{Platform: platform, Secret: made.Secret, Public: made.Public}
	}
	in, err := a.o.Store.CreateInstance(r.Context(), set, id, time.Now())
	if err != nil {
		internalError(w, r, "create Instance", err)
		return
	}
	a.o.Instances.Changed(in.ID)
	writeJSON(w, http.StatusCreated, a.instanceInfo(in, c))
}

// editInstance changes an Instance's settings. A connected Instance uses
// them from its next attempt on, a reconnect after a drop included.
func (a *api) editInstance(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	e, ok := readInstanceEdit(w, r)
	if !ok {
		return
	}
	if e.Platform != nil && *e.Platform != in.Identity.Platform {
		writeError(w, http.StatusBadRequest, "An Instance's Voice platform can't be changed. Create a new Instance instead.")
		return
	}
	if msg := refuseIdentityEdit(e, in); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if in.Identity.Platform.Properties().BotAccounts {
		// It names the same installation, maybe written differently.
		e.ServerAddress = nil
	}
	set := e.apply(in.Settings)
	if msg := validateInstance(in.Identity.Platform, set); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if !a.sourcesExist(w, r, set) {
		return
	}
	var newSecret *string
	if e.Token != nil {
		token, ok := a.replacementToken(w, r, in, *e.Token)
		if !ok {
			return
		}
		in.Identity.Secret, newSecret = token, &token
	}
	err := a.o.Store.UpdateInstance(r.Context(), in.ID, set, newSecret)
	if errors.Is(err, store.ErrNotFound) {
		// The Instance, or a source, went away meanwhile.
		writeError(w, http.StatusNotFound, "No such Instance, or no such Track or Playlist for its sources.")
		return
	}
	if err != nil {
		internalError(w, r, "update Instance", err)
		return
	}
	switchedOff := in.Settings.NowPlayingInDescription && !set.NowPlayingInDescription
	in.Settings = set
	if switchedOff {
		a.o.Instances.HideNowPlaying(in.ID)
	}
	a.o.Instances.Reconfigure(in.ID, instance.Config(in))
	a.o.Instances.SetBehaviour(in.ID, instance.BehaviourOf(in.Settings))
	a.o.Instances.Changed(in.ID)
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

// deleteInstance disconnects the Instance and removes it.
func (a *api) deleteInstance(w http.ResponseWriter, r *http.Request, _ *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	if !a.disconnect(w, r, in.ID) {
		return
	}
	err := a.o.Store.DeleteInstance(r.Context(), in.ID)
	if errors.Is(err, store.ErrNotFound) {
		noSuchInstance(w)
		return
	}
	if err != nil {
		internalError(w, r, "delete Instance", err)
		return
	}
	a.o.Instances.Changed(in.ID)
	w.WriteHeader(http.StatusNoContent)
}

// connectInstance starts connecting the Instance and answers at once; the
// status says how far it got. The Instance reconnects after a restart.
func (a *api) connectInstance(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	if err := a.o.Store.SetInstanceConnected(r.Context(), in.ID, true); err != nil {
		internalError(w, r, "mark Instance connected", err)
		return
	}
	in.Connected = true
	a.o.Instances.Restore(in)
	a.o.Instances.Connect(in.ID, instance.Config(in))
	writeJSON(w, http.StatusAccepted, a.instanceInfo(in, c))
}

func (a *api) disconnectInstance(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	if err := a.o.Store.SetInstanceConnected(r.Context(), in.ID, false); err != nil {
		internalError(w, r, "mark Instance disconnected", err)
		return
	}
	in.Connected = false
	if !a.disconnect(w, r, in.ID) {
		return
	}
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

// disconnect waits for the Instance to leave its Voice server, or answers
// 504 if it takes too long.
func (a *api) disconnect(w http.ResponseWriter, r *http.Request, id int64) bool {
	ctx, cancel := context.WithTimeout(r.Context(), disconnectTimeout)
	defer cancel()
	if err := a.o.Instances.Disconnect(ctx, id); err != nil {
		writeError(w, http.StatusGatewayTimeout, "The Instance is still leaving its Voice server; try again.")
		return false
	}
	return true
}

// instanceChannels lists the channels of the Instance's Voice server, as far
// as they are known: on a platform with bot accounts also while the Instance
// isn't connected.
func (a *api) instanceChannels(w http.ResponseWriter, r *http.Request, _ *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	chs, err := a.o.Instances.Channels(in.ID)
	if errors.Is(err, instance.ErrNotConnected) && in.Identity.Platform.Properties().BotAccounts {
		a.offlineChannels(w, r, in)
		return
	}
	if errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	}
	if err != nil {
		internalError(w, r, "list channels", err)
		return
	}
	writeJSON(w, http.StatusOK, chs)
}

type moveRequest struct {
	ChannelID       string `json:"channelId"`
	ChannelPassword string `json:"channelPassword"`
}

// moveInstance moves the connected Instance to another channel.
func (a *api) moveInstance(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	var req moveRequest
	if !readJSON(w, r, &req, "Send a JSON object with channelId.") {
		return
	}
	if req.ChannelPassword != "" && !in.Identity.Platform.Properties().Passwords {
		writeError(w, http.StatusBadRequest, noPasswordsMsg(in.Identity.Platform))
		return
	}
	chs, err := a.o.Instances.Channels(in.ID)
	if errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	}
	if err != nil {
		internalError(w, r, "list channels", err)
		return
	}
	i := slices.IndexFunc(chs, func(ch voice.Channel) bool { return ch.ID == req.ChannelID })
	if i < 0 {
		writeError(w, http.StatusBadRequest, "The Voice server has no such channel.")
		return
	}
	if reason := chs[i].Unavailable; reason != "" {
		writeError(w, http.StatusConflict, fmt.Sprintf("The Instance can't join this channel: %s.", reason))
		return
	}
	err = a.o.Instances.Move(r.Context(), in.ID, req.ChannelID, req.ChannelPassword)
	if errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("The Voice server refused the move: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

// playOnInstance plays a Track on the Instance now, in place of what plays;
// for a folder, its first Track plays and the rest go to the front of the
// Queue. While the Instance reconnects, it starts once it is back.
func (a *api) playOnInstance(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	tracks, ok := a.libraryTracks(w, r)
	if !ok {
		return
	}
	err := a.o.Instances.Play(in.ID, tracks[0])
	if err == nil && len(tracks) > 1 {
		_, err = a.o.Instances.EnqueueAll(in.ID, queueItems(c, tracks[1:]), true)
	}
	if errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	}
	if err != nil {
		internalError(w, r, "play Track", err)
		return
	}
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

// stopInstance stops what the Instance plays.
func (a *api) stopInstance(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	if err := a.o.Instances.Stop(in.ID); errors.Is(err, instance.ErrNotConnected) {
		notConnected(w)
		return
	}
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}

type volumeRequest struct {
	Volume *int `json:"volume"`
}

// setInstanceVolume sets the Instance's volume, at once if it plays.
func (a *api) setInstanceVolume(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.loadInstance(w, r)
	if !ok {
		return
	}
	var req volumeRequest
	if !readJSON(w, r, &req, "Send a JSON object with volume, 0 to 100.") {
		return
	}
	if req.Volume == nil || *req.Volume < 0 || *req.Volume > 100 {
		writeError(w, http.StatusBadRequest, "The volume is 0 to 100.")
		return
	}
	if err := a.o.Store.SetInstanceVolume(r.Context(), in.ID, *req.Volume); err != nil {
		internalError(w, r, "set volume", err)
		return
	}
	in.Volume = *req.Volume
	a.o.Instances.SetVolume(in.ID, in.Volume)
	writeJSON(w, http.StatusOK, a.instanceInfo(in, c))
}
