package chat_test

import (
	"strings"
	"testing"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/chat"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

const sourceURL = "https://example.org/acoustic-bot"

// stop stands in for a command that needs a Permission.
var stop = chat.Command{
	Name:    "stop",
	Summary: "stop playback",
	Needs:   []access.Permission{access.PlaybackControl},
	Run:     func(chat.Call) string { return "stopped" },
}

type bot struct {
	t  *testing.T
	db *store.Store
	r  *chat.Router
	in store.Instance
	// owner is an Owner with no Voice identity yet.
	owner store.User
	// controller is a Role with playback.control.
	controller access.Role
}

func newBot(t *testing.T, prefix string) *bot {
	t.Helper()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	owner, err := db.CreateFirstOwner(ctx, "alice", "h", now)
	if err != nil {
		t.Fatal(err)
	}
	in, err := db.CreateInstance(ctx, store.InstanceSettings{
		Name: "Lounge", Nickname: "Lounge Bot", ServerAddress: "ts.example.org", CommandPrefix: prefix,
	}, store.InstanceIdentity{Secret: "s"}, now)
	if err != nil {
		t.Fatal(err)
	}
	controller, err := db.CreateRole(ctx, "Controller", []access.Permission{access.PlaybackControl}, now)
	if err != nil {
		t.Fatal(err)
	}
	r := chat.New(chat.Options{Store: db, SourceURL: sourceURL, Now: func() time.Time { return now }}, stop)
	return &bot{t: t, db: db, r: r, in: in, owner: owner, controller: controller}
}

func (b *bot) grant(g access.Grant) {
	b.t.Helper()
	g.Role = b.controller.ID
	if _, err := b.db.CreateGrant(b.t.Context(), g, now); err != nil {
		b.t.Fatal(err)
	}
}

// say sends text privately from a speaker and returns the answer.
func (b *bot) say(from voice.Speaker, text string) string {
	b.t.Helper()
	return b.r.Handle(b.t.Context(), b.in.ID, voice.Message{Text: text, From: from, Private: true})
}

var (
	stranger = voice.Speaker{ID: "5", UID: "uid-stranger=", Nickname: "Stranger"}
	aliceTS  = voice.Speaker{ID: "6", UID: "uid-alice=", Nickname: "Alice"}
)

func TestAGuestsHelpListsOnlyWhatTheyMayUse(t *testing.T) {
	b := newBot(t, "!")

	help := b.say(stranger, "!help")

	for _, want := range []string{"!help", "!link", "!source"} {
		if !strings.Contains(help, want) {
			t.Errorf("help = %q, want it to list %s", help, want)
		}
	}
	if strings.Contains(help, "!stop") {
		t.Errorf("help = %q, want no !stop for a Guest", help)
	}
}

func TestACommandWithoutItsPermissionIsRefused(t *testing.T) {
	b := newBot(t, "!")

	got := b.say(stranger, "!stop")

	if got == "stopped" || !strings.Contains(got, "!stop") {
		t.Errorf("Guest's !stop = %q, want a refusal naming !stop", got)
	}
}

func TestTheCommandPrefixIsTheInstances(t *testing.T) {
	b := newBot(t, ".")

	if got := b.say(stranger, "!help"); got != "" {
		t.Errorf("!help with prefix . = %q, want no answer", got)
	}
	if got := b.say(stranger, ".HELP"); !strings.Contains(got, ".source") {
		t.Errorf(".HELP = %q, want help listing .source", got)
	}
	if got := b.say(stranger, "just chatting"); got != "" {
		t.Errorf("plain chat = %q, want no answer", got)
	}
}

func TestAGuestIsCheckedAgainstTheGuestsGrantsOnThatInstance(t *testing.T) {
	b := newBot(t, "!")
	b.grant(access.Grant{Subject: access.Subject{Kind: access.SubjectGuests}, Instance: b.in.ID})

	if got := b.say(stranger, "!stop"); got != "stopped" {
		t.Errorf("Guest's !stop with a Guests Grant on the Instance = %q, want stopped", got)
	}
	if help := b.say(stranger, "!help"); !strings.Contains(help, "!stop") {
		t.Errorf("help = %q, want it to list !stop", help)
	}
}

func TestAServerGroupGrantCoversItsMembers(t *testing.T) {
	b := newBot(t, "!")
	b.grant(access.Grant{Subject: access.Subject{Kind: access.SubjectServerGroup, VoiceServer: "ts.example.org", ServerGroup: 9}})

	member := stranger
	member.ServerGroups = []int64{6, 9}
	if got := b.say(member, "!stop"); got != "stopped" {
		t.Errorf("member's !stop = %q, want stopped", got)
	}
	if got := b.say(stranger, "!stop"); got == "stopped" {
		t.Errorf("non-member's !stop = %q, want a refusal", got)
	}
}

func TestLinkingMakesTheBotRecogniseTheUser(t *testing.T) {
	b := newBot(t, "!")
	if got := b.say(aliceTS, "!stop"); got == "stopped" {
		t.Fatalf("unlinked !stop = %q, want a refusal", got)
	}
	code, _, err := b.db.CreateLinkCode(t.Context(), b.owner.ID, now)
	if err != nil {
		t.Fatal(err)
	}

	got := b.say(aliceTS, "!link "+code)

	if !strings.Contains(got, "alice") {
		t.Errorf("!link = %q, want it to name the User alice", got)
	}
	if got := b.say(aliceTS, "!stop"); got != "stopped" {
		t.Errorf("Owner's !stop after linking = %q, want stopped", got)
	}
}

func TestAWrongLinkCodeIsRefused(t *testing.T) {
	b := newBot(t, "!")

	for _, text := range []string{"!link ABCD-EFGH", "!link"} {
		got := b.say(aliceTS, text)
		if got == "" || strings.Contains(got, "alice") {
			t.Errorf("%s = %q, want a refusal", text, got)
		}
	}
	if got := b.say(aliceTS, "!stop"); got == "stopped" {
		t.Errorf("!stop = %q, want a refusal", got)
	}
}

func TestSourcePrintsTheSourceLink(t *testing.T) {
	b := newBot(t, "!")

	if got := b.say(stranger, "!source"); !strings.Contains(got, sourceURL) {
		t.Errorf("!source = %q, want %s", got, sourceURL)
	}
}

func TestAServerGroupGrantNeverCoversAnyoneOnAnotherVoicePlatform(t *testing.T) {
	b := newBot(t, "!")
	b.grant(access.Grant{Subject: access.Subject{Kind: access.SubjectServerGroup, VoiceServer: "ts.example.org", ServerGroup: 9}})
	in, err := b.db.CreateInstance(t.Context(), store.InstanceSettings{
		Name: "Stage", Nickname: "Stage Bot", ServerAddress: "ts.example.org:9987", CommandPrefix: "!",
	}, store.InstanceIdentity{Platform: voice.Fluxer, Secret: "s"}, now)
	if err != nil {
		t.Fatal(err)
	}
	member := stranger
	member.ServerGroups = []int64{9}
	if got := b.say(member, "!stop"); got != "stopped" {
		t.Fatalf("on TeamSpeak: !stop = %q, want stopped", got)
	}

	b.in = in
	if got := b.say(member, "!stop"); got == "stopped" {
		t.Error("the server-group Grant applied on a Fluxer Instance at the same address")
	}
}

func TestDroppedSinusBotCommandsDontExist(t *testing.T) {
	b := newBot(t, "!")
	help := b.say(stranger, "!help")

	for _, name := range []string{"say", "sub", "unsub", "subchan", "unsubchan", "mode", "password", "register", "registration", "!stop", "prefix"} {
		got := b.say(stranger, "!"+name+" x")
		if !strings.Contains(got, "Unknown command") {
			t.Errorf("!%s = %q, want an unknown command", name, got)
		}
		if strings.Contains(help, "!"+name+" ") {
			t.Errorf("help lists !%s", name)
		}
	}
}

func TestUnknownCommandsInTheChannelGetNoAnswer(t *testing.T) {
	b := newBot(t, "!")

	got := b.r.Handle(t.Context(), b.in.ID, voice.Message{Text: "!other-bots-command", From: stranger})

	if got != "" {
		t.Errorf("unknown command in the channel = %q, want no answer", got)
	}
}

func TestACommandNameEndsAtAnyWhitespace(t *testing.T) {
	b := newBot(t, "!")

	if got := b.say(stranger, "!source\tplease"); !strings.Contains(got, sourceURL) {
		t.Errorf("!source<TAB>please = %q, want the source link", got)
	}
}
