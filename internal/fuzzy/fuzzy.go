// Package fuzzy answers how well a search query matches a text, the way
// fzf does: the query's letters must appear in the text in order, and a
// match scores higher when its letters start words or run on together, and
// lower for the gaps between them. Case and accents are ignored.
//
// The scoring is a port of fzf's FuzzyMatchV2 and its bonus rules
// (https://github.com/junegunn/fzf, src/algo/algo.go), copyright (c) 2013
// Junegunn Choi, under the MIT licence; see docker/NOTICE.
package fuzzy

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// fzf's scores.
const (
	scoreMatch        = 16
	scoreGapStart     = -3
	scoreGapExtension = -1

	// bonusBoundary is for a letter that starts a word.
	bonusBoundary = scoreMatch / 2
	// bonusNonWord is for matching a character that isn't part of a word.
	bonusNonWord = scoreMatch / 2
	// bonusCamel123 is for an upper-case letter after a lower-case one,
	// or a digit after a non-digit.
	bonusCamel123 = bonusBoundary + scoreGapExtension
	// bonusConsecutive is the least each letter of a run gets, so that a
	// run beats the same letters with gaps.
	bonusConsecutive = -(scoreGapStart + scoreGapExtension)
	// bonusFirstCharMultiplier weighs the bonus of a query's first letter.
	bonusFirstCharMultiplier = 2
	// bonusBoundaryWhite and bonusBoundaryDelimiter are for a word that
	// starts after white space or a delimiter.
	bonusBoundaryWhite     = bonusBoundary + 2
	bonusBoundaryDelimiter = bonusBoundary + 1
)

// MinScore is the least score a query may average per letter for a close
// match. Letters scattered with gaps average below scoreMatch; "blcd" in
// Black Dog, the weakest of the agreed examples, averages 24.
const MinScore = 20

// Result is how well a query matched a text.
type Result struct {
	// Score is higher for a better match.
	Score int
	// Positions are the matched runes of the text, counted in runes of
	// the original text, in order.
	Positions []int
}

// Close reports whether a match of query with that score is a close one:
// on average at least MinScore per letter of the query.
func Close(query string, score int) bool {
	n := 0
	for _, term := range strings.Fields(query) {
		n += utf8.RuneCountInString(term)
	}
	return n > 0 && score >= n*MinScore
}

// Match reports whether every word of query appears in text, its letters
// in order, and how well. Words match independently, anywhere in the
// text; their scores add up. A query without words matches nothing.
func Match(query, text string) (Result, bool) {
	return NewQuery(query).Match(NewText(text))
}

// Text is a text prepared for matching many queries against.
type Text struct {
	folded []rune
	bonus  []int8
}

// NewText prepares text for matching.
func NewText(text string) Text {
	n := utf8.RuneCountInString(text)
	t := Text{folded: make([]rune, 0, n), bonus: make([]int8, 0, n)}
	prev := charWhite
	for _, r := range text {
		c := classOf(r)
		t.folded = append(t.folded, fold(r))
		t.bonus = append(t.bonus, int8(bonusFor(prev, c)))
		prev = c
	}
	return t
}

// Len is the text's length in runes.
func (t Text) Len() int { return len(t.folded) }

// Query is a query prepared for matching against many texts.
type Query struct {
	terms [][]rune
}

// NewQuery prepares query: its words, folded.
func NewQuery(query string) Query {
	var q Query
	for _, w := range strings.Fields(query) {
		term := make([]rune, 0, len(w))
		for _, r := range w {
			term = append(term, fold(r))
		}
		q.terms = append(q.terms, term)
	}
	return q
}

// Empty reports whether the query has no words.
func (q Query) Empty() bool { return len(q.terms) == 0 }

// Match reports whether every word of q appears in t, and how well.
func (q Query) Match(t Text) (Result, bool) {
	if q.Empty() {
		return Result{}, false
	}
	var res Result
	for _, term := range q.terms {
		if !subsequence(term, t.folded) {
			return Result{}, false
		}
	}
	for _, term := range q.terms {
		score, pos := t.align(term)
		res.Score += score
		res.Positions = append(res.Positions, pos...)
	}
	slices.Sort(res.Positions)
	res.Positions = slices.Compact(res.Positions)
	return res, true
}

// subsequence reports whether term's runes appear in text in order.
func subsequence(term, text []rune) bool {
	i := 0
	for _, r := range text {
		if i < len(term) && r == term[i] {
			i++
		}
	}
	return i == len(term)
}

// noScore marks a cell that no alignment reaches.
const noScore = -1 << 30

// align finds the best-scoring way to match term's runes, in order, in t
// (which holds them as a subsequence), and returns its score and
// positions. It fills fzf's score matrix: cell (i, j) is the best score
// of matching term[:i+1] with term[i] at text rune j.
func (t Text) align(term []rune) (int, []int) {
	m, n := len(term), len(t.folded)
	score := make([]int, m*n)
	// from is the text rune the previous letter matched at; run is the
	// bonus of the first letter of the run (i, j) ends.
	from := make([]int, m*n)
	run := make([]int, m*n)
	for j := range n {
		score[j] = noScore
		if t.folded[j] == term[0] {
			b := int(t.bonus[j])
			score[j] = scoreMatch + b*bonusFirstCharMultiplier
			run[j] = b
		}
	}
	for i := 1; i < m; i++ {
		row, prev := i*n, (i-1)*n
		// gap is the best score with term[i-1] matched before j-1, with
		// the gap up to j already charged, and gapFrom where.
		gap, gapFrom := noScore, -1
		for j := range n {
			score[row+j] = noScore
			if j >= 2 {
				if gap > noScore {
					gap += scoreGapExtension
				}
				if s := score[prev+j-2]; s > noScore && s+scoreGapStart > gap {
					gap, gapFrom = s+scoreGapStart, j-2
				}
			}
			if t.folded[j] != term[i] {
				continue
			}
			b := int(t.bonus[j])
			if j >= 1 && score[prev+j-1] > noScore {
				rb := run[prev+j-1]
				if b >= bonusBoundary && b > rb {
					rb = b
				}
				score[row+j] = score[prev+j-1] + scoreMatch + max(b, bonusConsecutive, rb)
				from[row+j], run[row+j] = j-1, rb
			}
			if gap > noScore && gap+scoreMatch+b > score[row+j] {
				score[row+j] = gap + scoreMatch + b
				from[row+j], run[row+j] = gapFrom, b
			}
		}
	}
	last := (m - 1) * n
	best := 0
	for j := 1; j < n; j++ {
		if score[last+j] > score[last+best] {
			best = j
		}
	}
	pos := make([]int, m)
	for i, j := m-1, best; i >= 0; i-- {
		pos[i] = j
		j = from[i*n+j]
	}
	return score[last+best], pos
}

// Character classes, as fzf has them. Word characters come after
// charDelimiter.
type charClass int

const (
	charWhite charClass = iota
	charNonWord
	charDelimiter
	charLower
	charUpper
	charLetter
	charNumber
)

// delimiters separate the parts of a name, like a path's slashes.
const delimiters = "/,:;|"

func classOf(r rune) charClass {
	switch {
	case unicode.IsLower(r):
		return charLower
	case unicode.IsUpper(r):
		return charUpper
	case unicode.IsNumber(r):
		return charNumber
	case unicode.IsLetter(r):
		return charLetter
	case unicode.IsSpace(r):
		return charWhite
	case strings.ContainsRune(delimiters, r):
		return charDelimiter
	}
	return charNonWord
}

// bonusFor is the bonus for matching a character of class c after one of
// class prev.
func bonusFor(prev, c charClass) int {
	if c > charDelimiter {
		switch prev {
		case charWhite:
			return bonusBoundaryWhite
		case charDelimiter:
			return bonusBoundaryDelimiter
		case charNonWord:
			return bonusBoundary
		}
	}
	switch {
	case prev == charLower && c == charUpper, prev != charNumber && c == charNumber:
		return bonusCamel123
	case c == charNonWord, c == charDelimiter:
		return bonusNonWord
	case c == charWhite:
		return bonusBoundaryWhite
	}
	return 0
}

// unaccented are letters that are not a base letter plus an accent in
// Unicode, but that people type as one.
var unaccented = map[rune]rune{
	'ø': 'o', 'ł': 'l', 'đ': 'd', 'ħ': 'h', 'ı': 'i', 'ŧ': 't', 'ŀ': 'l',
}

// fold maps r to the rune it compares as: lower case, without accents.
// One rune stays one rune, so positions in the folded text are positions
// in the original.
func fold(r rune) rune {
	if r < utf8.RuneSelf {
		return unicode.ToLower(r)
	}
	if d := norm.NFD.String(string(r)); d != "" {
		r, _ = utf8.DecodeRuneInString(d)
	}
	r = unicode.ToLower(r)
	if u, ok := unaccented[r]; ok {
		return u
	}
	return r
}
