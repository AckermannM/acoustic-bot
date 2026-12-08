package chat_test

import (
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/access"
)

// withStations adds Stations to b's Library and returns their IDs by name.
func withStations(t *testing.T, b *bot, names ...string) map[string]int64 {
	t.Helper()
	ids := map[string]int64{}
	for _, n := range names {
		s, err := b.db.CreateStation(t.Context(), n, "https://radio.example.org/"+strings.ReplaceAll(n, " ", ""), 0, b.owner.ID, now)
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = s.ID
	}
	return ids
}

func TestStreamPlaysAStationFoundByNameOrID(t *testing.T) {
	b, p := newDJ(t, access.PlaybackControl)
	ids := withStations(t, b, "Radio Paradise", "FIP")

	got := b.say(stranger, "!stream paradise")
	if p.playing == nil || !p.playing.Station || p.playing.Title != "Radio Paradise" ||
		p.playing.URL != "https://radio.example.org/RadioParadise" {
		t.Fatalf("!stream paradise: playing %+v, want the Station Radio Paradise from its link", p.playing)
	}
	if got != "Playing the Station Radio Paradise." {
		t.Errorf("!stream = %q", got)
	}
	if b.say(stranger, "!stream #2"); p.playing.Title != "FIP" || p.playing.ID != ids["FIP"] {
		t.Errorf("!stream #2: playing %+v, want FIP", p.playing)
	}
	if got := b.say(stranger, "!stream blue monday"); !strings.Contains(got, "No Station") || p.playing.Title != "FIP" {
		t.Errorf("!stream naming a Track = %q, playing %+v; want no Station found", got, p.playing)
	}
	list := b.say(stranger, "!stream")
	if !strings.Contains(list, "#1 Radio Paradise") || !strings.Contains(list, "#2 FIP") {
		t.Errorf("!stream alone = %q, want the Stations listed with their IDs", list)
	}
}

func TestStreamNeedsPlaybackControl(t *testing.T) {
	b, p := newDJ(t, access.PlaySound)
	withStations(t, b, "FIP")
	if got := b.say(stranger, "!stream fip"); !strings.Contains(got, "may not") || p.playing != nil {
		t.Errorf("!stream without playback control = %q, playing %+v; want a refusal", got, p.playing)
	}
	if help := b.say(stranger, "!help"); strings.Contains(help, "!stream") {
		t.Errorf("help = %q, want no !stream", help)
	}
}
