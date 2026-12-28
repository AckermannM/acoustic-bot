// Package fluxerfake is a Fluxer installation in memory, for tests of the
// Fluxer adapter. It adds to fluxer-go's own fake server what the adapter
// needs from a real one: communities that follow READY, voice as the server
// answers it, and rooms in place of LiveKit's.
//
// The order of the voice events is the one seen on a real installation in
// December 2026. A join is granted, and the bot appears in the channel once
// it is in the room. A move of the bot's own is granted, then the bot is
// reported out of voice with its connection ID unchanged, and then in the new
// channel once it is in the new room. A command for a channel that doesn't
// exist gets no answer, and neither does a move before the bot is shown in the
// channel it is in.
package fluxerfake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/fluxer"
	"github.com/coder/websocket"
	fluxergo "github.com/invaliduser231/fluxer-go"
	"github.com/invaliduser231/fluxer-go/fluxertest"
)

const (
	// Token is the bot token the installation accepts at first.
	Token = "1000.secret"
	// BotID is the bot account's user ID.
	BotID = "1000"
	// VoiceTokenPrefix starts every token for a room.
	VoiceTokenPrefix = "voice-token-"
)

// Server is a fake Fluxer installation with one bot account.
type Server struct {
	// Address is the installation's, as an Instance manager enters it.
	Address string
	// API is fluxer-go's fake server behind it: the API with its request
	// log, failures and messages, and the gateway's sessions. Its own voice
	// state isn't used.
	API *fluxertest.Server

	// order keeps the events of one voice command together: Fluxer never
	// reports the bot in a new channel before it is out of the old one.
	order sync.Mutex

	mu          sync.Mutex
	communities []string
	connections map[string]*connection // by connection ID
	grants      map[string]grant       // by token
	rooms       []*Room
	refuse      string
	refuseRoom  error
	holdRooms   chan struct{}
	heldRooms   []string
	endpoint    string
	// fronts are the open gateway connections of the bot.
	fronts map[*websocket.Conn]struct{}
	// people are the voice states of everyone but the bot.
	people []fluxergo.VoiceState
	next   int
}

// connection is a connection of the bot to voice.
type connection struct {
	community string
	// channel is the channel the bot is shown in, "" while it isn't in the
	// room yet.
	channel string
	// token is that of its latest grant.
	token string
}

type grant struct {
	connection, community, channel, token string
}

// New starts an installation whose bot account is in no community. It stops
// when the test ends.
func New(t testing.TB) *Server {
	s := &Server{API: fluxertest.NewServer(Token), connections: map[string]*connection{}, grants: map[string]grant{},
		fronts:   map[*websocket.Conn]struct{}{},
		endpoint: "https://voice.fluxer.invalid/livekit"}
	// As a real installation: with fluxer-go's shorter one, a busy machine
	// answers too late, and the bot drops the connection.
	s.API.SetHeartbeatInterval(heartbeatInterval)
	s.API.SetUser(fluxergo.User{ID: BotID, Username: "music", Bot: true})
	s.API.Handle("GET /v1/applications/@me", func(w http.ResponseWriter, _ *http.Request) {
		fluxertest.WriteJSON(w, fluxergo.Application{ID: "77", Name: "music", BotPublic: true})
	})
	s.serveDirectChannels()
	s.serveOwnMember()
	mux := http.NewServeMux()
	front := httptest.NewServer(mux)
	s.Address = front.URL
	mux.HandleFunc("GET /.well-known/fluxer", func(w http.ResponseWriter, _ *http.Request) {
		fluxertest.WriteJSON(w, map[string]any{
			"api_code_version": 1,
			"endpoints": map[string]string{
				"api_public": s.API.URL, "gateway": "ws" + strings.TrimPrefix(front.URL, "http") + "/gateway", "webapp": front.URL,
			},
			"features": map[string]bool{"voice_enabled": true, "self_hosted": true},
		})
	})
	mux.HandleFunc("GET /gateway", s.serveGateway)
	t.Cleanup(func() {
		front.CloseClientConnections()
		s.API.CloseClientConnections()
		front.Close()
		s.API.Close()
	})
	return s
}

// Platform returns the adapter with the fake's rooms.
func (s *Server) Platform() fluxer.Platform { return fluxer.Platform{JoinRoom: s.JoinRoom} }

// AddCommunity puts the bot account in a community with these channels.
func (s *Server) AddCommunity(id, name string, channels ...fluxergo.Channel) {
	for i := range channels {
		channels[i].GuildID = id
	}
	s.API.AddGuild(fluxergo.Guild{ID: id, Name: name, Channels: channels, OwnerID: "1",
		Roles: []fluxergo.Role{{ID: id, Name: "@everyone",
			Permissions: fluxergo.PermViewChannel | fluxergo.PermConnect | fluxergo.PermSpeak | fluxergo.PermSendMessages |
				fluxergo.PermChangeNickname}}})
	s.API.AddMember(id, fluxergo.Member{User: &fluxergo.User{ID: BotID, Username: "music", Bot: true}, Roles: []string{}})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.communities = append(s.communities, id)
}

// Category is a channel category.
func Category(id, name string, position int) fluxergo.Channel {
	return fluxergo.Channel{ID: id, Type: fluxergo.ChannelCategory, Name: name, Position: position}
}

// Deny takes permissions away from everyone in a channel.
func Deny(ch fluxergo.Channel, perms fluxergo.Permissions) fluxergo.Channel {
	ch.PermissionOverwrites = append(slices.Clone(ch.PermissionOverwrites),
		fluxergo.Overwrite{ID: ch.GuildID, Type: fluxergo.OverwriteRole, Deny: perms})
	return ch
}

// PeerToPeer makes a voice channel one whose calls connect people directly.
func PeerToPeer(ch fluxergo.Channel) fluxergo.Channel {
	ch.RTCP2P = true
	return ch
}

// VoiceChannel is a voice channel, in the category with the ID category or,
// for "", in none.
func VoiceChannel(id, name, category string, position int) fluxergo.Channel {
	return fluxergo.Channel{ID: id, Type: fluxergo.ChannelVoice, Name: name, ParentID: category, Position: position}
}

// serveGateway passes a gateway connection through to the API's gateway,
// except for the voice commands, which it answers itself.
func (s *Server) serveGateway(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	back, res, err := websocket.Dial(ctx, s.API.GatewayURL()+"?"+r.URL.RawQuery, nil)
	if res != nil && res.Body != nil {
		defer func() { _ = res.Body.Close() }()
	}
	if err != nil {
		http.Error(w, "gateway", http.StatusBadGateway)
		return
	}
	defer func() { _ = back.CloseNow() }()
	front, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = front.CloseNow() }()
	s.mu.Lock()
	s.fronts[front] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.fronts, front)
	}()

	fromServer := make(chan struct{})
	go func() {
		defer close(fromServer)
		for {
			kind, data, err := back.Read(ctx)
			if err != nil {
				closeLike(front, err)
				return
			}
			if front.Write(ctx, kind, data) != nil {
				return
			}
			var p struct {
				T string `json:"t"`
			}
			if json.Unmarshal(data, &p) == nil && p.T == "READY" {
				go s.announceCommunities()
			}
		}
	}()
	for {
		kind, data, err := front.Read(ctx)
		if err != nil {
			closeLike(back, err)
			break
		}
		var p struct {
			Op int                        `json:"op"`
			D  map[string]json.RawMessage `json:"d"`
		}
		if json.Unmarshal(data, &p) == nil && p.Op == 4 {
			s.voiceCommand(ctx, front, text(p.D["guild_id"]), text(p.D["channel_id"]), text(p.D["connection_id"]))
			continue
		}
		if back.Write(ctx, kind, data) != nil {
			break
		}
	}
	cancel()
	<-fromServer
}

// CloseGateway closes the bot's gateway connection with a code and a reason.
func (s *Server) CloseGateway(code websocket.StatusCode, reason string) {
	s.mu.Lock()
	fronts := slices.Collect(maps.Keys(s.fronts))
	s.mu.Unlock()
	for _, front := range fronts {
		_ = front.Close(code, reason)
	}
}

func text(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

// closeLike closes c the way the other side of the proxy was closed.
func closeLike(c *websocket.Conn, err error) {
	if closed, ok := errors.AsType[websocket.CloseError](err); ok {
		_ = c.Close(closed.Code, closed.Reason)
		return
	}
	_ = c.CloseNow()
}

// announceCommunities sends the communities in full, as follows READY.
func (s *Server) announceCommunities() {
	s.mu.Lock()
	ids := slices.Clone(s.communities)
	s.mu.Unlock()
	for _, id := range ids {
		g := s.API.Guild(id)
		member, _ := s.API.GuildMember(id, BotID)
		states, people := s.peopleIn(id)
		s.API.Dispatch("GUILD_CREATE", fluxergo.GuildState{ID: id, Properties: g, Roles: g.Roles, Channels: g.Channels,
			Members: append(people, member), MemberCount: 1 + len(people), VoiceStates: append(s.states(id), states...)})
	}
}

// states returns the bot's voice states in a community.
func (s *Server) states(community string) []fluxergo.VoiceState {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []fluxergo.VoiceState{}
	for id, c := range s.connections {
		if c.community == community && c.channel != "" {
			out = append(out, fluxergo.VoiceState{GuildID: community, ChannelID: c.channel, UserID: BotID, ConnectionID: id})
		}
	}
	return out
}

func (s *Server) voiceCommand(ctx context.Context, front *websocket.Conn, community, channel, connID string) {
	s.mu.Lock()
	if code := s.refuse; code != "" && channel != "" {
		s.refuse = ""
		s.mu.Unlock()
		data, _ := json.Marshal(map[string]any{"op": 12, "d": map[string]string{"code": code, "message": "refused"}})
		_ = front.Write(ctx, websocket.MessageText, data)
		return
	}
	c := s.connections[connID]
	shown := c != nil && c.channel != ""
	s.mu.Unlock()
	switch {
	case channel == "":
		if c != nil {
			s.remove(connID)
		}
	case !slices.ContainsFunc(s.API.Guild(community).Channels, func(ch fluxergo.Channel) bool {
		return ch.ID == channel && ch.Type == fluxergo.ChannelVoice
	}):
		// No answer.
	case c == nil:
		s.mu.Lock()
		s.next++
		id := fmt.Sprintf("connection-%d", s.next)
		s.connections[id] = &connection{community: community}
		s.mu.Unlock()
		s.grant(id, community, channel)
	case !shown:
		// No answer.
	default:
		s.mu.Lock()
		c.channel = ""
		s.mu.Unlock()
		s.order.Lock()
		defer s.order.Unlock()
		s.grant(connID, community, channel)
		s.state(connID, community, "")
	}
}

// grant sends the bot a token for the room of a channel.
func (s *Server) grant(connID, community, channel string) {
	s.mu.Lock()
	s.next++
	token := fmt.Sprintf("%s%d", VoiceTokenPrefix, s.next)
	s.grants[token] = grant{connection: connID, community: community, channel: channel, token: token}
	if c := s.connections[connID]; c != nil {
		c.token = token
	}
	endpoint := s.endpoint
	s.mu.Unlock()
	s.API.Dispatch("VOICE_SERVER_UPDATE", fluxergo.VoiceServerUpdate{
		Token: token, Endpoint: endpoint, ConnectionID: connID, ChannelID: channel, GuildID: community,
	})
}

// state reports the bot's connection in a channel, or out of voice for "".
func (s *Server) state(connID, community, channel string) {
	s.API.Dispatch("VOICE_STATE_UPDATE", fluxergo.VoiceState{
		GuildID: community, ChannelID: channel, UserID: BotID, ConnectionID: connID,
	})
}

func (s *Server) remove(connID string) {
	s.mu.Lock()
	c := s.connections[connID]
	delete(s.connections, connID)
	s.mu.Unlock()
	if c != nil {
		s.state(connID, c.community, "")
	}
}

// RefuseVoice refuses the next join or move with a gateway error code, such
// as VOICE_CHANNEL_FULL.
func (s *Server) RefuseVoice(code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuse = code
}

// RefuseRoom makes joining the next room fail with err, after the gateway
// has allowed it.
func (s *Server) RefuseRoom(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuseRoom = err
}

// HoldRooms makes joining the rooms of these channels, or of all for none,
// take until release is called.
func (s *Server) HoldRooms(channels ...string) (release func()) {
	hold := make(chan struct{})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holdRooms, s.heldRooms = hold, channels
	return sync.OnceFunc(func() { close(hold) })
}

// SetVoiceEndpoint sets the address the gateway gives for rooms, for a test
// that joins them with LiveKit's SDK instead of JoinRoom.
func (s *Server) SetVoiceEndpoint(url string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endpoint = url
}

// Occupied returns the IDs of the channels the bot is shown in, sorted: more
// than one, or any after it left, is a ghost.
func (s *Server) Occupied() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for c := range maps.Values(s.connections) {
		if c.channel != "" {
			out = append(out, c.channel)
		}
	}
	slices.Sort(out)
	return out
}

// Drag moves the bot to another channel, as a moderator does: it is granted
// the new room without being reported out of voice.
func (s *Server) Drag(channel string) {
	for _, id := range s.connectionIDs() {
		s.mu.Lock()
		community := s.connections[id].community
		s.mu.Unlock()
		s.grant(id, community, channel)
	}
}

// ChangeRegion gives the bot a new room for the channel it is in, as when the
// channel's voice region changes.
func (s *Server) ChangeRegion() {
	for _, id := range s.connectionIDs() {
		s.mu.Lock()
		c := *s.connections[id]
		s.mu.Unlock()
		s.grant(id, c.community, c.channel)
	}
}

// Mute mutes the bot for everyone, or no longer, as a moderator does.
func (s *Server) Mute(muted bool) {
	for _, id := range s.connectionIDs() {
		s.mu.Lock()
		c := *s.connections[id]
		s.mu.Unlock()
		s.API.Dispatch("VOICE_STATE_UPDATE", fluxergo.VoiceState{
			GuildID: c.community, ChannelID: c.channel, UserID: BotID, ConnectionID: id, Mute: muted,
		})
	}
}

// Kick takes the bot out of voice, as a moderator does. After a lost room the
// gateway reports the same.
func (s *Server) Kick() {
	for _, id := range s.connectionIDs() {
		s.remove(id)
	}
}

func (s *Server) connectionIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Keys(s.connections))
}

// Room is a room the bot joined.
type Room struct {
	// Channel is the ID of the voice channel it belongs to.
	Channel string

	events fluxer.RoomEvents
	mu     sync.Mutex
	left   bool
	broken bool
	audio  [][]byte
	// talking are the connection IDs of who talks.
	talking []string
}

// JoinRoom is the adapter's way into a room.
func (s *Server) JoinRoom(ctx context.Context, _, token string, events fluxer.RoomEvents) (fluxer.Room, error) {
	s.mu.Lock()
	hold, held := s.holdRooms, s.heldRooms
	channel := s.grants[token].channel
	s.mu.Unlock()
	if hold != nil && (len(held) == 0 || slices.Contains(held, channel)) {
		select {
		case <-hold:
		case <-ctx.Done():
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	g, ok := s.grants[token]
	delete(s.grants, token)
	err := s.refuseRoom
	s.refuseRoom = nil
	c := s.connections[g.connection]
	if err == nil && (!ok || c == nil) {
		err = errors.New("fluxerfake: unauthorized")
	}
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	r := &Room{Channel: g.channel, events: events}
	s.rooms = append(s.rooms, r)
	s.mu.Unlock()
	go s.show(g)
	return r, nil
}

// heartbeatInterval is how often the bot has to say that it is still there.
const heartbeatInterval = 41250 * time.Millisecond

// showDelay is how long after it joined a room the bot is shown in the
// channel; a real installation takes about 25 ms.
const showDelay = 10 * time.Millisecond

// show reports the bot in the channel of the room it joined, unless it has
// left since or been granted another room: Fluxer ignores someone who joins
// with a grant that a later one has replaced.
func (s *Server) show(g grant) {
	time.Sleep(showDelay)
	s.order.Lock()
	defer s.order.Unlock()
	s.mu.Lock()
	c := s.connections[g.connection]
	if c != nil && c.token != g.token {
		c = nil
	}
	if c != nil {
		c.channel = g.channel
	}
	s.mu.Unlock()
	if c != nil {
		s.state(g.connection, g.community, g.channel)
	}
}

// Rooms returns every room the bot has joined so far, left or not.
func (s *Server) Rooms() []*Room {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.rooms)
}

// Disconnect leaves the room.
func (r *Room) Disconnect() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.left = true
}

// SendOpus records the frame; it fails once the room was left or lost.
func (r *Room) SendOpus(frame []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.left || r.broken {
		return errors.New("fluxerfake: not in the room")
	}
	r.audio = append(r.audio, slices.Clone(frame))
	return nil
}

// Audio returns the frames sent to the room, an empty one for each end of the
// audio.
func (r *Room) Audio() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.audio)
}

// Talk makes a device of someone in the room, put there with EnterVoice, start
// or stop talking.
func (r *Room) Talk(person, device string, talking bool) {
	id := connectionID(person, device)
	r.mu.Lock()
	r.talking = slices.DeleteFunc(r.talking, func(s string) bool { return s == id })
	if talking {
		r.talking = append(r.talking, id)
	}
	r.mu.Unlock()
	r.events.TalkingChanged()
}

// Talking returns the connection IDs of who talks.
func (r *Room) Talking() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.talking)
}

// Connected reports whether the room works.
func (r *Room) Connected() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.left && !r.broken
}

// Left reports whether the bot has left the room by itself.
func (r *Room) Left() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.left
}

// Lose ends the room for good, as when the network fails for long. LiveKit's
// reason after a moderator's disconnect is Removed.
func (r *Room) Lose(reason string) {
	r.breakOff()
	r.events.Lost(reason)
}

// Removed is the reason LiveKit gives when the server took the bot out.
const Removed = "removed by server"

// Falter makes the room reconnect, as when the network fails, until Recover or
// Lose.
func (r *Room) Falter() {
	r.breakOff()
	r.events.Reconnecting()
}

// Recover ends what Falter began: the room works again.
func (r *Room) Recover() {
	r.mu.Lock()
	r.broken = false
	r.mu.Unlock()
	r.events.Reconnected()
}

func (r *Room) breakOff() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.broken = true
}
