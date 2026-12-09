package instance_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/voice"
)

func TestWhereFindsTheConnectedInstancesInTheChannelsOfThoseUIDs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newManager(t)
		inLounge := cfg
		inLounge.Channel = "Music/Lounge"
		m.Connect(9, cfg)
		m.Connect(7, cfg)
		m.Connect(8, inLounge)
		m.Connect(6, cfg)
		time.Sleep(time.Minute) // attempts to one Voice server take turns
		synctest.Wait()
		if err := m.Disconnect(t.Context(), 6); err != nil {
			t.Fatal(err)
		}
		p.Join(bob) // in Music
		p.Join(voice.Client{ID: "12", UID: "uid-carol", Nickname: "Carol", ChannelID: "1"})
		synctest.Wait()

		for _, c := range []struct {
			uids []string
			want []int64
		}{
			{[]string{"uid-bob"}, []int64{7, 9}},
			{[]string{"uid-nobody", "uid-bob"}, []int64{7, 9}},
			{[]string{"uid-carol"}, nil},
			{nil, nil},
		} {
			if got := m.Where(c.uids); !slices.Equal(got, c.want) {
				t.Errorf("Where(%q) = %v, want %v", c.uids, got, c.want)
			}
		}

		p.MoveClient("11", "3")
		if got := m.Where([]string{"uid-bob"}); !slices.Equal(got, []int64{8}) {
			t.Errorf("Where(uid-bob) after Bob moved to the Lounge = %v, want [8]", got)
		}
	})
}
