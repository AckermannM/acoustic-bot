// Package chat answers chat commands sent to an Instance on its Voice
// server (PRD 4.6). Every command starts with the Instance's command
// prefix and is checked against the caller's effective Permissions on that
// Instance: a recognised User's (through a linked Voice identity), a
// server group's, or the Guests'.
package chat

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// Store is what commands need from the database.
type Store interface {
	Instance(ctx context.Context, id int64) (store.Instance, error)
	Policy(ctx context.Context) (access.Policy, error)
	UserByVoiceIdentity(ctx context.Context, uid string) (store.User, error)
	RedeemLinkCode(ctx context.Context, code, uid string, now time.Time) (store.User, error)
	CreatePasswordReset(ctx context.Context, userID int64, kind store.ResetKind, now, expires time.Time) (string, error)
	Track(ctx context.Context, id int64) (store.Track, error)
	SearchLibrary(ctx context.Context, query string, limit int) (store.LibraryHits, error)
	SetInstanceVolume(ctx context.Context, id int64, volume int) error
	SetInstanceRepeat(ctx context.Context, id int64, mode store.RepeatMode) error
	SetInstanceShuffle(ctx context.Context, id int64, on bool) error
	Playlists(ctx context.Context) ([]store.Playlist, error)
	Playlist(ctx context.Context, id int64) (store.Playlist, error)
	PlaylistTracks(ctx context.Context, id int64) ([]store.Track, error)
	Stations(ctx context.Context) ([]store.Station, error)
	activity.Recorder
}

// Options configures a Router.
type Options struct {
	Store Store
	// SourceURL is the source-code link (AGPL-3.0 §13).
	SourceURL string
	// PublicURL is where people reach the web UI, without a trailing
	// slash; the reset command's links start with it. "" means the Host
	// can't build them.
	PublicURL string
	// Player, if set, adds the playback commands, which play on it.
	Player Player
	// TrackPath returns the file a Track's blob is in; the playback
	// commands need it.
	TrackPath func(blob string) (string, error)
	// Jobs, if set with Player, runs the link commands as Link jobs: the
	// commands that play links as Streams if it streams, those that save
	// links to the Library and play them if it saves.
	Jobs *linkjobs.Jobs
	// Later, if set, sends a message in answer to the chat message m on
	// the Instance with that ID after its command returned: for link
	// commands that take longer than LinkWait, why they are slow and
	// their answer. Without it they wait, silently.
	Later func(ctx context.Context, instanceID int64, m voice.Message, text string)
	// Whisper, if set, sends text privately to the sender to on the
	// Instance with that ID, whatever the sender wrote in: !reset in the
	// channel sends its link this way. Without it, !reset works only in
	// a private message.
	Whisper func(ctx context.Context, instanceID int64, to voice.Speaker, text string) error
	// Features tells whether a Feature switch is on; a command whose
	// feature is off answers with the switch's reason, whoever sends it.
	Features feature.Check
	// Forced is what the environment forces of the Feature switches, so
	// the reason for one forced off names its variable.
	Forced feature.Overrides
	// LinkWait is how long a link command waits for its answer before
	// it says that the answer comes later; DefaultLinkWait if 0.
	LinkWait time.Duration
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	Log *slog.Logger
}

// Command is one chat command.
type Command struct {
	// Name is what follows the prefix, in lower case.
	Name    string
	Aliases []string
	// Args describes the arguments for help, such as "<code>".
	Args    string
	Summary string
	// Needs lists Permissions on the Instance, any of which allows the
	// command; none means everyone may use it.
	Needs []access.Permission
	// NeedsAll lists Permissions on the Instance the command needs, on
	// top of Needs, every one of them.
	NeedsAll []access.Permission
	// When lists the Feature switches the command needs on. One that is
	// off refuses everyone with its reason, before the Permissions are
	// checked, and hides the command from help.
	When []feature.ID
	// Identity is whether the command is about the sender's Voice identity.
	// Where those can't be linked, it says so and isn't in help.
	Identity bool
	// Run carries the command out and returns the answer.
	Run func(Call) string
}

// Call is one use of a Command.
type Call struct {
	Ctx      context.Context
	Instance store.Instance
	Message  voice.Message
	// User is the User the sender's Voice identity is linked to, or nil.
	User *store.User
	// Args is what follows the command's name, trimmed.
	Args string
	// Permissions are the sender's on the Instance.
	Permissions access.Set
}

// Prefix is the Instance's command prefix.
func (c Call) Prefix() string { return c.Instance.Settings.CommandPrefix }

// platform is what is known about the Instance's Voice platform.
func (c Call) platform() voice.Properties { return c.Instance.Identity.Platform.Properties() }

// Router finds the command a message names and runs it for a caller who
// may.
type Router struct {
	o        Options
	log      *slog.Logger
	commands []Command
}

// New returns a Router with the built-in commands (help, link, source),
// the playback commands if o has a Player, and extra.
func New(o Options, extra ...Command) *Router {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.LinkWait == 0 {
		o.LinkWait = DefaultLinkWait
	}
	r := &Router{o: o, log: o.Log}
	if r.log == nil {
		r.log = slog.Default()
	}
	r.commands = append([]Command{
		{Name: "help", Summary: "list the commands you may use", Run: r.help},
		{Name: "link", Args: "<code>", Summary: "link your Voice identity to your User, with the code from the web UI", Identity: true, Run: r.link},
		{Name: "reset", Summary: "get a link, privately, to reset the password of the User this Voice identity is linked to", Identity: true, Run: r.reset},
		{Name: "source", Summary: "print the link to acoustic-bot's source code", Run: r.source},
	}, extra...)
	if o.Player != nil {
		r.commands = append(r.commands, r.playback()...)
	}
	if o.Player != nil && o.Jobs.CanStream() {
		r.commands = append(r.commands, r.links()...)
	}
	if o.Player != nil && o.Jobs.CanSave() {
		r.commands = append(r.commands, r.downloadCommands()...)
	}
	return r
}

// record adds to the activity log that the sender of c did action to
// subject on c's Instance: their User if their Voice identity is linked,
// else their nickname. The change has happened by then, so a failure to
// log it is only logged.
func (r *Router) record(c Call, action activity.Action, subject string) {
	e := activity.Entry{At: r.o.Now(), Actor: c.Message.From.Nickname, Action: action, Subject: subject, Instance: c.Instance.Settings.Name}
	if c.User != nil {
		e.UserID, e.Actor = c.User.ID, c.User.Username
	}
	activity.Record(c.Ctx, r.o.Store, r.log, e)
}

// internalErrorReply is the answer when something went wrong on the Host.
const internalErrorReply = "Something went wrong on the Host's side. Try again later."

// Handle answers a chat message sent to the Instance with that ID, or
// returns "" when there is nothing to say: the message isn't a command, or
// is an unknown one in the channel, where other bots may share the
// prefix.
func (r *Router) Handle(ctx context.Context, instanceID int64, m voice.Message) string {
	in, err := r.o.Store.Instance(ctx, instanceID)
	if err != nil {
		r.log.Error("chat: look up Instance", "instance", instanceID, "err", err)
		return ""
	}
	prefix := in.Settings.CommandPrefix
	text := strings.TrimSpace(m.Text)
	if prefix == "" || !strings.HasPrefix(text, prefix) {
		return ""
	}
	rest := text[len(prefix):]
	name, args := rest, ""
	if i := strings.IndexFunc(rest, unicode.IsSpace); i >= 0 {
		name, args = rest[:i], rest[i:]
	}
	name = strings.ToLower(name)
	if name == "" {
		return ""
	}
	cmd, ok := r.find(name)
	if !ok {
		if !m.Private {
			return ""
		}
		return fmt.Sprintf("Unknown command %s%s. Send %shelp for the commands you may use.", prefix, name, prefix)
	}

	if off, err := r.off(ctx, cmd.When...); err != nil {
		r.log.Error("chat: read Feature switch", "instance", instanceID, "err", err)
		return internalErrorReply
	} else if off != nil {
		return r.o.Forced.Reason(off.ID)
	}
	call := Call{Ctx: ctx, Instance: in, Message: m, Args: strings.TrimSpace(args)}
	if cmd.Identity && !call.platform().VoiceIdentities {
		return fmt.Sprintf("%s%s doesn't work on %s yet: for now, everyone there is a Guest.", prefix, cmd.Name, call.platform().Name)
	}
	if call.Permissions, err = r.permissions(ctx, &call); err != nil {
		r.log.Error("chat: look up Permissions", "instance", instanceID, "err", err)
		return internalErrorReply
	}
	if !allowed(cmd, call.Permissions) {
		msg := fmt.Sprintf("You may not use %s%s on this Instance.", prefix, cmd.Name)
		if call.User == nil && call.platform().VoiceIdentities {
			msg += fmt.Sprintf(" If you are a User on this Host, link this Voice identity with %slink and a code from the web UI.", prefix)
		}
		return msg
	}
	return cmd.Run(call)
}

func (r *Router) find(name string) (Command, bool) {
	for _, c := range r.commands {
		if c.Name == name || slices.Contains(c.Aliases, name) {
			return c, true
		}
	}
	return Command{}, false
}

// permissions recognises the sender, filling in call.User, and returns
// their Permissions on the Instance.
func (r *Router) permissions(ctx context.Context, call *Call) (access.Set, error) {
	policy, err := r.o.Store.Policy(ctx)
	if err != nil {
		return access.Set{}, err
	}
	who := access.Principal{ServerGroups: call.Message.From.ServerGroups}
	if uid := call.Message.From.UID; uid != "" && call.platform().VoiceIdentities {
		u, err := r.o.Store.UserByVoiceIdentity(ctx, uid)
		switch {
		case err == nil:
			call.User = &u
			who.User, who.Owner = u.ID, u.Owner
		case !errors.Is(err, store.ErrNotFound):
			return access.Set{}, err
		}
	}
	in := call.Instance
	return policy.On(who, access.Instance{ID: in.ID, Platform: in.Identity.Platform, VoiceServer: in.Settings.ServerAddress}), nil
}

// off returns the first of the Feature switches ids that is off, or nil
// if none is.
func (r *Router) off(ctx context.Context, ids ...feature.ID) (*feature.Switch, error) {
	for _, id := range ids {
		on, err := r.o.Features.On(ctx, id)
		if err != nil {
			return nil, err
		}
		if !on {
			sw := feature.Get(id)
			return &sw, nil
		}
	}
	return nil, nil
}

func allowed(c Command, perms access.Set) bool {
	return perms.HasAll(c.NeedsAll...) && (len(c.Needs) == 0 || perms.HasAny(c.Needs...))
}

// help lists the commands the caller may use.
func (r *Router) help(call Call) string {
	prefix := call.Prefix()
	var b strings.Builder
	b.WriteString("Commands you may use:")
	for _, c := range r.commands {
		if !allowed(c, call.Permissions) || c.Identity && !call.platform().VoiceIdentities {
			continue
		}
		if off, err := r.off(call.Ctx, c.When...); off != nil || err != nil {
			continue
		}
		b.WriteString("\n" + prefix + c.Name)
		if c.Args != "" {
			b.WriteString(" " + c.Args)
		}
		b.WriteString(" – " + c.Summary)
		if len(c.Aliases) > 0 {
			b.WriteString(" (also " + prefix + strings.Join(c.Aliases, ", "+prefix) + ")")
		}
	}
	return b.String()
}

func (r *Router) source(Call) string {
	return "acoustic-bot is free software under the AGPL-3.0-or-later. Source code: " + r.o.SourceURL
}

// link links the sender's Voice identity to the User whose link code they
// send.
func (r *Router) link(c Call) string {
	prefix := c.Prefix()
	if c.Args == "" {
		return fmt.Sprintf("Send %slink and the code the web UI shows you, such as %slink ABCD-1234.", prefix, prefix)
	}
	if c.Message.From.UID == "" {
		return "The Voice server didn't say who you are, so there is nothing to link. Try again in a moment."
	}
	u, err := r.o.Store.RedeemLinkCode(c.Ctx, c.Args, c.Message.From.UID, r.o.Now())
	if errors.Is(err, store.ErrNotFound) {
		return "That code is wrong, used or expired. Get a new one in the web UI."
	}
	if err != nil {
		r.log.Error("chat: redeem link code", "err", err)
		return internalErrorReply
	}
	r.log.Info("Voice identity linked", "user_id", u.ID, "uid", c.Message.From.UID)
	return fmt.Sprintf("Linked: this Voice identity is now %s's.", u.Username)
}

// resetLinkLifetime is how long a reset link sent in chat works.
const resetLinkLifetime = time.Hour

// reset sends the User the sender's Voice identity is linked to a
// one-time link to reset their password. The link signs in as the User,
// so it is only ever sent privately: asked in the channel, it goes to the
// sender in a private message.
func (r *Router) reset(c Call) string {
	prefix := c.Prefix()
	if c.User == nil {
		return fmt.Sprintf("This Voice identity isn't linked to a User. Link it first with %slink and a code from the web UI, or ask an Admin for a reset link.", prefix)
	}
	askPrivately := fmt.Sprintf("Send %sreset to me in a private message: a reset link must not be posted where others can read it.", prefix)
	if !c.Message.Private && r.o.Whisper == nil {
		return askPrivately
	}
	if r.o.PublicURL == "" {
		return "This Host has no web address set, so it can't build a reset link. Ask an Admin for one."
	}
	now := r.o.Now()
	token, err := r.o.Store.CreatePasswordReset(c.Ctx, c.User.ID, store.ResetByChat, now, now.Add(resetLinkLifetime))
	if err != nil {
		r.log.Error("chat: issue password reset", "err", err)
		return internalErrorReply
	}
	link := fmt.Sprintf("Open this link within an hour to choose a new password for %s: %s/reset-password#%s",
		c.User.Username, r.o.PublicURL, token)
	if c.Message.Private {
		r.log.Info("password reset link sent in chat", "user_id", c.User.ID)
		return link
	}
	if err := r.o.Whisper(c.Ctx, c.Instance.ID, c.Message.From, link); err != nil {
		r.log.Warn("chat: send password reset link privately", "user_id", c.User.ID, "err", err)
		return "I couldn't send you a private message. " + askPrivately
	}
	r.log.Info("password reset link sent in chat", "user_id", c.User.ID)
	return "I've sent you the reset link in a private message."
}
