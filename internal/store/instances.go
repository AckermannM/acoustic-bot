package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// InstanceSettings are the settings of an Instance a User edits.
type InstanceSettings struct {
	Name           string
	Nickname       string
	ServerAddress  string
	ServerPassword string
	// Channel is the channel's path, parents first, separated by "/".
	Channel string
	// ChannelID names the channel by its ID instead; set, it wins over
	// Channel.
	ChannelID       string
	ChannelPassword string
	// CommandPrefix starts every chat command, such as "!".
	CommandPrefix string
	// NowPlayingInChat announces each Track the Instance starts in its
	// channel's chat.
	NowPlayingInChat bool
	// NowPlayingInDescription shows the Track the Instance plays in its
	// description on the Voice server.
	NowPlayingInDescription bool
	// IdleSource plays when the Instance has nothing to play, and
	// StartupSource when it connects.
	IdleSource    Source
	StartupSource Source
	// TalkDuckVolume is the volume music plays at while others talk in the
	// Instance's channel, and SoundDuckVolume while a Sound plays, each in
	// percent of its volume.
	TalkDuckVolume  int
	SoundDuckVolume int
	// AloneMode is what the Instance does while alone in its channel.
	AloneMode AloneMode
	// FollowUID is the UID, on the Instance's Voice server, of the client whose channel the
	// Instance moves to whenever they move; "" follows nobody.
	FollowUID string
	// RememberChannel makes the channel the Instance is moved to its
	// channel from then on.
	RememberChannel bool
	// ReturnAfterKick makes the Instance reconnect after a server kick.
	ReturnAfterKick bool
}

// Defaults for a new Instance's behaviour settings.
const (
	DefaultTalkDuckVolume  = 50
	DefaultSoundDuckVolume = 30
)

// Source is a Track or a Playlist an Instance plays by itself: at most one
// of the two IDs is set, and neither for nothing.
type Source struct {
	Track    int64
	Playlist int64
}

// IsZero reports whether s is nothing.
func (s Source) IsZero() bool { return s == Source{} }

// InstanceIdentity is an Instance's identity on its Voice platform. It is
// given when the Instance is created and isn't one of its settings.
type InstanceIdentity struct {
	// Platform is the Voice platform, fixed for good.
	Platform voice.PlatformID
	// Community is the ID of the community it belongs to, on a Voice
	// platform that has them.
	Community string
	// Secret is the exported identity, private key included, or a bot
	// account's token.
	Secret string
	// Public is what the Voice server shows of it, such as a TeamSpeak UID
	// or a bot account's user ID.
	Public string
}

// Instance is one bot identity connected to one Voice server.
type Instance struct {
	ID       int64
	Settings InstanceSettings
	Identity InstanceIdentity
	// Connected is whether a User wants the Instance connected.
	Connected bool
	// Volume is the playback volume in percent.
	Volume int
	// Repeat and Shuffle say how the Instance plays Playlists.
	Repeat    RepeatMode
	Shuffle   bool
	CreatedAt time.Time
}

const instanceColumns = `id, voice_platform, community, name, nickname, server_address, server_password, channel,
	channel_id, channel_password, command_prefix, identity_secret, identity_public, connected, volume, created_at,
	now_playing_chat, now_playing_description, repeat, shuffle,
	ifnull(idle_track_id, 0), ifnull(idle_playlist_id, 0), ifnull(startup_track_id, 0), ifnull(startup_playlist_id, 0),
	talk_duck_volume, sound_duck_volume, alone_mode, follow_uid, remember_channel, return_after_kick`

// CreateInstance adds an Instance with its identity, on TeamSpeak 3 if that
// names no Voice platform. It starts out disconnected.
func (s *Store) CreateInstance(ctx context.Context, set InstanceSettings, id InstanceIdentity, now time.Time) (Instance, error) {
	if id.Platform == "" {
		id.Platform = voice.TeamSpeak3
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO instances (voice_platform, community, name, nickname, server_address, server_password, channel,
			channel_id, channel_password, command_prefix, identity_secret, identity_public, created_at,
			now_playing_chat, now_playing_description,
			idle_track_id, idle_playlist_id, startup_track_id, startup_playlist_id,
			talk_duck_volume, sound_duck_volume, alone_mode, follow_uid, remember_channel, return_after_kick)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id.Platform, id.Community, set.Name, set.Nickname, set.ServerAddress, set.ServerPassword, set.Channel,
		set.ChannelID, set.ChannelPassword, set.CommandPrefix, id.Secret, id.Public, now.Unix(),
		set.NowPlayingInChat, set.NowPlayingInDescription,
		nullID(set.IdleSource.Track), nullID(set.IdleSource.Playlist),
		nullID(set.StartupSource.Track), nullID(set.StartupSource.Playlist),
		set.TalkDuckVolume, set.SoundDuckVolume, aloneMode(set.AloneMode), set.FollowUID,
		set.RememberChannel, set.ReturnAfterKick)
	if err != nil {
		return Instance{}, fkErr(err)
	}
	n, err := res.LastInsertId()
	if err != nil {
		return Instance{}, err
	}
	set.AloneMode = aloneMode(set.AloneMode)
	return Instance{ID: n, Settings: set, Identity: id, Volume: DefaultVolume, Repeat: RepeatOff,
		CreatedAt: time.Unix(now.Unix(), 0)}, nil
}

// Instances returns every Instance, oldest first.
func (s *Store) Instances(ctx context.Context) ([]Instance, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+instanceColumns+` FROM instances ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Instance{}
	for rows.Next() {
		in, err := scanInstance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// Instance returns the Instance with that ID.
func (s *Store) Instance(ctx context.Context, id int64) (Instance, error) {
	in, err := scanInstance(s.db.QueryRowContext(ctx, `SELECT `+instanceColumns+` FROM instances WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Instance{}, ErrNotFound
	}
	return in, err
}

// UpdateInstance replaces the Instance's settings. Its identity stays, but a
// secret other than "" replaces the identity's, such as a bot account's new
// token. An idle or startup source that doesn't exist is ErrNotFound.
func (s *Store) UpdateInstance(ctx context.Context, id int64, set InstanceSettings, secret string) error {
	return fkErr(one(s.db.ExecContext(ctx, `
		UPDATE instances SET name = ?, nickname = ?, server_address = ?, server_password = ?,
			channel = ?, channel_id = ?, channel_password = ?, command_prefix = ?,
			now_playing_chat = ?, now_playing_description = ?,
			idle_track_id = ?, idle_playlist_id = ?, startup_track_id = ?, startup_playlist_id = ?,
			talk_duck_volume = ?, sound_duck_volume = ?, alone_mode = ?, follow_uid = ?,
			remember_channel = ?, return_after_kick = ?,
			identity_secret = ifnull(nullif(?, ''), identity_secret)
		WHERE id = ?`,
		set.Name, set.Nickname, set.ServerAddress, set.ServerPassword, set.Channel, set.ChannelID,
		set.ChannelPassword, set.CommandPrefix, set.NowPlayingInChat, set.NowPlayingInDescription,
		nullID(set.IdleSource.Track), nullID(set.IdleSource.Playlist),
		nullID(set.StartupSource.Track), nullID(set.StartupSource.Playlist),
		set.TalkDuckVolume, set.SoundDuckVolume, aloneMode(set.AloneMode), set.FollowUID,
		set.RememberChannel, set.ReturnAfterKick, secret, id)))
}

// SetInstanceChannel makes the channel with that ID, and its password, the
// Instance's channel, as Remember last channel does when it is moved.
func (s *Store) SetInstanceChannel(ctx context.Context, id int64, channelID, password string) error {
	return one(s.db.ExecContext(ctx, `
		UPDATE instances SET channel = '', channel_id = ?, channel_password = ? WHERE id = ?`,
		channelID, password, id))
}

// aloneMode is m as stored: "" is AloneOff.
func aloneMode(m AloneMode) AloneMode {
	if m == "" {
		return AloneOff
	}
	return m
}

// SetInstanceConnected records whether a User wants the Instance connected.
func (s *Store) SetInstanceConnected(ctx context.Context, id int64, connected bool) error {
	return one(s.db.ExecContext(ctx, `UPDATE instances SET connected = ? WHERE id = ?`, connected, id))
}

// RepeatMode is what an Instance repeats: nothing, the Track that plays,
// or its Playlist when it ends.
type RepeatMode string

const (
	// RepeatOff repeats nothing.
	RepeatOff RepeatMode = "off"
	// RepeatOne loops the Track that plays, ahead of the Queue.
	RepeatOne RepeatMode = "one"
	// RepeatPlaylist starts the Playlist over when it ends.
	RepeatPlaylist RepeatMode = "playlist"
)

// Valid reports whether m is a repeat mode Instances offer.
func (m RepeatMode) Valid() bool {
	return m == RepeatOff || m == RepeatOne || m == RepeatPlaylist
}

// AloneMode is what an Instance does while it is alone in its channel.
type AloneMode string

const (
	// AloneOff plays on as before.
	AloneOff AloneMode = "off"
	// AloneMute plays on, silent, until someone joins.
	AloneMute AloneMode = "mute"
	// AloneStop holds the Track where it is until someone joins.
	AloneStop AloneMode = "stop"
)

// Valid reports whether m is an Alone mode Instances offer.
func (m AloneMode) Valid() bool {
	return m == AloneOff || m == AloneMute || m == AloneStop
}

// DefaultVolume is a new Instance's volume in percent.
const DefaultVolume = 50

// SetInstanceVolume sets the Instance's playback volume in percent.
func (s *Store) SetInstanceVolume(ctx context.Context, id int64, volume int) error {
	return one(s.db.ExecContext(ctx, `UPDATE instances SET volume = ? WHERE id = ?`, volume, id))
}

// SetInstanceRepeat sets what the Instance repeats.
func (s *Store) SetInstanceRepeat(ctx context.Context, id int64, mode RepeatMode) error {
	return one(s.db.ExecContext(ctx, `UPDATE instances SET repeat = ? WHERE id = ?`, mode, id))
}

// SetInstanceShuffle sets whether the Instance shuffles Playlists.
func (s *Store) SetInstanceShuffle(ctx context.Context, id int64, on bool) error {
	return one(s.db.ExecContext(ctx, `UPDATE instances SET shuffle = ? WHERE id = ?`, on, id))
}

// DeleteInstance removes the Instance, identity and all.
func (s *Store) DeleteInstance(ctx context.Context, id int64) error {
	return one(s.db.ExecContext(ctx, `DELETE FROM instances WHERE id = ?`, id))
}

// one checks that a statement changed exactly one row, or returns
// ErrNotFound.
func one(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func scanInstance(row interface{ Scan(...any) error }) (Instance, error) {
	var in Instance
	var created int64
	err := row.Scan(&in.ID, &in.Identity.Platform, &in.Identity.Community, &in.Settings.Name, &in.Settings.Nickname, &in.Settings.ServerAddress,
		&in.Settings.ServerPassword, &in.Settings.Channel, &in.Settings.ChannelID, &in.Settings.ChannelPassword,
		&in.Settings.CommandPrefix, &in.Identity.Secret, &in.Identity.Public, &in.Connected, &in.Volume, &created,
		&in.Settings.NowPlayingInChat, &in.Settings.NowPlayingInDescription, &in.Repeat, &in.Shuffle,
		&in.Settings.IdleSource.Track, &in.Settings.IdleSource.Playlist,
		&in.Settings.StartupSource.Track, &in.Settings.StartupSource.Playlist,
		&in.Settings.TalkDuckVolume, &in.Settings.SoundDuckVolume, &in.Settings.AloneMode, &in.Settings.FollowUID,
		&in.Settings.RememberChannel, &in.Settings.ReturnAfterKick)
	if err != nil {
		return Instance{}, err
	}
	in.CreatedAt = time.Unix(created, 0)
	return in, nil
}
