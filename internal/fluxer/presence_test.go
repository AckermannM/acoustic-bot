package fluxer_test

import (
	"slices"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/fluxer/fluxerfake"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// present waits until the Session shows exactly these clients.
func present(t *testing.T, s voice.Session, what string, want ...voice.Client) {
	t.Helper()
	eventually(t, what, func() bool { return slices.Equal(s.Clients(), want) })
}

func TestASessionKnowsWhoIsInWhichVoiceChannel(t *testing.T) {
	s := newServer(t)
	s.AddPerson("1", "501", "anna", "Anna B")
	s.AddPerson("1", "502", "ben", "")
	s.EnterVoice("1", "10", "501", "phone")
	session := connect(t, s)
	anna := voice.Client{ID: "501", UID: "501", Nickname: "Anna B", ChannelID: "10"}
	ben := voice.Client{ID: "502", UID: "502", Nickname: "ben", ChannelID: "11"}

	// Not the bot itself, which is in voice too.
	present(t, session, "who was there before", anna)

	s.EnterVoice("1", "11", "502", "laptop")
	present(t, session, "ben joined", ben, anna)

	s.EnterVoice("1", "11", "501", "phone")
	anna.ChannelID = "11"
	present(t, session, "anna moved", anna, ben)

	s.LeaveVoice("502", "laptop")
	present(t, session, "ben left", anna)

	// Anna's other device; the one that changed channel last comes first.
	s.EnterVoice("1", "12", "501", "laptop")
	elsewhere := anna
	elsewhere.ChannelID = "12"
	present(t, session, "anna came with a second device", elsewhere, anna)
	s.LeaveVoice("501", "laptop")
	present(t, session, "anna's second device left", anna)

	s.RemovePerson("1", "501")
	present(t, session, "anna left the community")
}

// Of who was there first, Fluxer says no more than the ID at first.
func TestABotInAVoiceChannelIsKnownAsOne(t *testing.T) {
	s := newServer(t)
	s.AddBot("1", "601", "early")
	s.AddBot("1", "602", "late")
	s.AddPerson("1", "501", "anna", "")
	s.EnterVoice("1", "11", "601", "bot")
	s.EnterVoice("1", "11", "501", "phone")
	session := connect(t, s)
	anna := voice.Client{ID: "501", UID: "501", Nickname: "anna", ChannelID: "11"}
	early := voice.Client{ID: "601", UID: "601", Nickname: "early", ChannelID: "11", Bot: true}
	late := voice.Client{ID: "602", UID: "602", Nickname: "late", ChannelID: "11", Bot: true}
	present(t, session, "who was there before", anna, early)
	s.EnterVoice("1", "11", "602", "bot")
	present(t, session, "another bot came", late, anna, early)
}

func TestASessionKnowsWhoTalksInItsChannel(t *testing.T) {
	s := newServer(t)
	s.AddPerson("1", "501", "anna", "")
	s.AddPerson("1", "502", "ben", "")
	session := connect(t, s)
	s.EnterVoice("1", "11", "502", "laptop")
	s.EnterVoice("1", "11", "501", "phone")
	anna := voice.Client{ID: "501", UID: "501", Nickname: "anna", ChannelID: "11"}
	ben := voice.Client{ID: "502", UID: "502", Nickname: "ben", ChannelID: "11"}
	present(t, session, "both are quiet", anna, ben)
	talking := func(c voice.Client) voice.Client { c.Talking = true; return c }

	drain(session)
	latest(s).Talk("501", "phone", true)
	eventually(t, "a change", func() bool { return drain(session) })
	present(t, session, "anna talks", talking(anna), ben)
	latest(s).Talk("501", "phone", false)
	eventually(t, "another change", func() bool { return drain(session) })
	present(t, session, "anna is quiet", anna, ben)

	// Whoever leaves the channel no longer talks there, whatever its room
	// says, and neither does anybody once the bot is elsewhere.
	latest(s).Talk("501", "phone", true)
	latest(s).Talk("502", "laptop", true)
	s.EnterVoice("1", "10", "501", "phone")
	anna.ChannelID = "10"
	present(t, session, "anna left while she talked", anna, talking(ben))
	if err := session.Move(t.Context(), "10", ""); err != nil {
		t.Fatal(err)
	}
	present(t, session, "the bot left ben", anna, ben)
	latest(s).Talk("501", "phone", true)
	present(t, session, "anna talks in the new channel", talking(anna), ben)

	// A broken room can't tell when they stop.
	latest(s).Falter()
	present(t, session, "the room falters", anna, ben)
}

func TestWhoComesAndGoesIsAChange(t *testing.T) {
	s := newServer(t)
	s.AddPerson("1", "501", "anna", "")
	session := connect(t, s)
	changes := make(chan struct{}, 100)
	go func() {
		for range session.Changes() {
			changes <- struct{}{}
		}
	}()
	// Settled: nothing about the bot's own arrival is left to come.
	eventually(t, "the bot is shown", func() bool { return slices.Equal(s.Occupied(), []string{"11"}) })
	for _, step := range []func(){
		func() { s.EnterVoice("1", "11", "501", "phone") },
		func() { s.LeaveVoice("501", "phone") },
	} {
		before := len(session.Clients())
		step()
		eventually(t, "a change of who is there", func() bool {
			select {
			case <-changes:
				return len(session.Clients()) != before
			default:
				return false
			}
		})
	}
}

func TestPeopleInAnotherCommunityArentOnThisVoiceServer(t *testing.T) {
	s := newServer(t)
	s.AddCommunity("2", "Work", fluxerfake.VoiceChannel("40", "Meeting", "", 0))
	s.AddPerson("2", "501", "anna", "")
	s.AddPerson("1", "502", "ben", "")
	s.EnterVoice("2", "40", "501", "phone")
	session := connect(t, s)
	s.EnterVoice("2", "40", "501", "laptop")
	s.EnterVoice("1", "11", "502", "phone")

	present(t, session, "only ben", voice.Client{ID: "502", UID: "502", Nickname: "ben", ChannelID: "11"})
}
