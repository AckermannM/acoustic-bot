package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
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
}

// InstanceIdentity is an Instance's identity on its Voice platform.
type InstanceIdentity struct {
	// Secret is the exported identity, private key included.
	Secret string
	// Public is what the Voice server shows of it, such as a TeamSpeak UID.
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
	Volume    int
	CreatedAt time.Time
}

const instanceColumns = `id, name, nickname, server_address, server_password, channel,
	channel_id, channel_password, command_prefix, identity_secret, identity_public, connected, volume, created_at,
	now_playing_chat, now_playing_description`

// CreateInstance adds an Instance with its identity. It starts out
// disconnected.
func (s *Store) CreateInstance(ctx context.Context, set InstanceSettings, id InstanceIdentity, now time.Time) (Instance, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO instances (name, nickname, server_address, server_password, channel,
			channel_id, channel_password, command_prefix, identity_secret, identity_public, created_at,
			now_playing_chat, now_playing_description)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		set.Name, set.Nickname, set.ServerAddress, set.ServerPassword, set.Channel,
		set.ChannelID, set.ChannelPassword, set.CommandPrefix, id.Secret, id.Public, now.Unix(),
		set.NowPlayingInChat, set.NowPlayingInDescription)
	if err != nil {
		return Instance{}, err
	}
	n, err := res.LastInsertId()
	if err != nil {
		return Instance{}, err
	}
	return Instance{ID: n, Settings: set, Identity: id, Volume: DefaultVolume, CreatedAt: time.Unix(now.Unix(), 0)}, nil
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

// UpdateInstance replaces the Instance's settings. Its identity stays.
func (s *Store) UpdateInstance(ctx context.Context, id int64, set InstanceSettings) error {
	return one(s.db.ExecContext(ctx, `
		UPDATE instances SET name = ?, nickname = ?, server_address = ?, server_password = ?,
			channel = ?, channel_id = ?, channel_password = ?, command_prefix = ?,
			now_playing_chat = ?, now_playing_description = ?
		WHERE id = ?`,
		set.Name, set.Nickname, set.ServerAddress, set.ServerPassword, set.Channel, set.ChannelID,
		set.ChannelPassword, set.CommandPrefix, set.NowPlayingInChat, set.NowPlayingInDescription, id))
}

// SetInstanceConnected records whether a User wants the Instance connected.
func (s *Store) SetInstanceConnected(ctx context.Context, id int64, connected bool) error {
	return one(s.db.ExecContext(ctx, `UPDATE instances SET connected = ? WHERE id = ?`, connected, id))
}

// DefaultVolume is a new Instance's volume in percent.
const DefaultVolume = 50

// SetInstanceVolume sets the Instance's playback volume in percent.
func (s *Store) SetInstanceVolume(ctx context.Context, id int64, volume int) error {
	return one(s.db.ExecContext(ctx, `UPDATE instances SET volume = ? WHERE id = ?`, volume, id))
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
	err := row.Scan(&in.ID, &in.Settings.Name, &in.Settings.Nickname, &in.Settings.ServerAddress,
		&in.Settings.ServerPassword, &in.Settings.Channel, &in.Settings.ChannelID, &in.Settings.ChannelPassword,
		&in.Settings.CommandPrefix, &in.Identity.Secret, &in.Identity.Public, &in.Connected, &in.Volume, &created,
		&in.Settings.NowPlayingInChat, &in.Settings.NowPlayingInDescription)
	if err != nil {
		return Instance{}, err
	}
	in.CreatedAt = time.Unix(created, 0)
	return in, nil
}
