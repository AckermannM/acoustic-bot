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
