package fuzzy_test

import (
	"slices"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/fuzzy"
)

// rank returns the texts that query matches, best first; texts that
// score the same keep their order.
func rank(query string, texts ...string) []string {
	type hit struct {
		text  string
		score int
	}
	var hits []hit
	for _, t := range texts {
		if m, ok := fuzzy.Match(query, t); ok {
			hits = append(hits, hit{t, m.Score})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return b.score - a.score })
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.text
	}
	return out
}

// Similar titles that each contain the letters of the queries below, in
// order, but less well than Black Dog does.
var similar = []string{
	"Bleached Doors\tSome Band\tColdplay Covers",
	"Ballad of Dogs\tBlues Collective\t",
	"Blackbird Down\tThe Bloodhounds\t",
	"Blackout Dove\tLow Cards\t",
	"Black Dog\tLed Zeppelin\tLed Zeppelin IV",
}

func TestTheBestMatchComesFirst(t *testing.T) {
	for _, tc := range []struct {
		query, want string
	}{
		{"blado", "Black Dog\tLed Zeppelin\tLed Zeppelin IV"},
		{"blcd", "Black Dog\tLed Zeppelin\tLed Zeppelin IV"},
		{"zep dog", "Black Dog\tLed Zeppelin\tLed Zeppelin IV"},
	} {
		got := rank(tc.query, similar...)
		if len(got) == 0 || got[0] != tc.want {
			t.Errorf("%q ranks %q, want %q first", tc.query, got, tc.want)
		}
	}
}

func TestWordStartsAndRunsScoreHigher(t *testing.T) {
	for _, tc := range []struct {
		name, query, better, worse string
	}{
		{"word starts", "bd", "Big Data", "abode"},
		{"a run", "dog", "hotdog", "hodlolg"},
		{"camel case", "ld", "LowDown", "lowdown"},
		{"after a delimiter", "cd", "AC/DC", "acid"},
		{"no gap", "ab", "abc", "a-x-b"},
	} {
		if got := rank(tc.query, tc.worse, tc.better); len(got) != 2 || got[0] != tc.better {
			t.Errorf("%s: %q ranks %q, want %q first", tc.name, tc.query, got, tc.better)
		}
	}
}

func TestCaseAndAccentsAreIgnored(t *testing.T) {
	for _, tc := range []struct {
		query, text string
	}{
		{"motorhead", "Motörhead"},
		{"MOTORHEAD", "motörhead"},
		{"ä", "Ä"},
		{"Ä", "ä"},
		{"bjork", "Björk"},
		{"sigur ros", "Sigur Rós"},
		{"cafe", "CAFÉ"},
		{"oyvind", "Øyvind"},
		{"lodz", "Łódź"},
		{"ελλη", "ΕΛΛΗΝΙΚΆ"},
	} {
		if _, ok := fuzzy.Match(tc.query, tc.text); !ok {
			t.Errorf("%q doesn't match %q", tc.query, tc.text)
		}
	}
}

func TestLettersOutOfOrderDontMatch(t *testing.T) {
	for _, tc := range []struct {
		query, text string
	}{
		{"odg", "Black Dog"},
		{"gd", "dog"},
		{"zz", "Led Zeppelin"},
		{"", "Black Dog"},
		{"   ", "Black Dog"},
	} {
		if m, ok := fuzzy.Match(tc.query, tc.text); ok {
			t.Errorf("%q matches %q at %v, want no match", tc.query, tc.text, m.Positions)
		}
	}
}

func TestOnlyAStrongMatchIsClose(t *testing.T) {
	const blackDog = "Black Dog\tLed Zeppelin\tLed Zeppelin IV"
	for _, tc := range []struct {
		query, text string
		want        bool
	}{
		{"blado", blackDog, true},
		{"blcd", blackDog, true},
		{"zep dog", blackDog, true},
		{"motorhead", "Ace of Spades\tMotörhead\t", true},
		// Letters scattered across the text match, but not closely.
		{"eoe", "Ceremony\tNew Order\t", false},
		{"bonder", "Blue Monday\tNew Order\t", false},
	} {
		m, ok := fuzzy.Match(tc.query, tc.text)
		if !ok {
			t.Fatalf("%q doesn't match %q", tc.query, tc.text)
		}
		if got := fuzzy.Close(tc.query, m.Score); got != tc.want {
			t.Errorf("%q in %q (score %d): close = %v, want %v", tc.query, tc.text, m.Score, got, tc.want)
		}
	}
}

func TestPositionsReferToTheOriginalText(t *testing.T) {
	for _, tc := range []struct {
		query, text string
		want        []int
	}{
		{"blado", "Black Dog", []int{0, 1, 2, 6, 7}},
		// ö is one rune of the original, whatever folding does to it.
		{"motorhead", "Motörhead", []int{0, 1, 2, 3, 4, 5, 6, 7, 8}},
		{"head", "Motörhead", []int{5, 6, 7, 8}},
		// Each word matches on its own; positions come back in order.
		{"dog zep", "Black Dog\tLed Zeppelin", []int{6, 7, 8, 14, 15, 16}},
		// Runes, not bytes: ü and ł are two bytes each.
		{"lz", "Über łza", []int{5, 6}},
	} {
		m, ok := fuzzy.Match(tc.query, tc.text)
		if !ok || !slices.Equal(m.Positions, tc.want) {
			t.Errorf("%q in %q: positions %v (match %v), want %v", tc.query, tc.text, m.Positions, ok, tc.want)
		}
	}
}
