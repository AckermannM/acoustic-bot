package fluxer

import (
	"regexp"
	"strings"
	"unicode/utf16"
)

const (
	// messageMax is the most a bot can send in one message, in UTF-16
	// units.
	messageMax = 4000
	// linkMax is the longest link Fluxer recognises, in bytes.
	linkMax = 2048
	// markup are the characters Fluxer lets a backslash take the meaning
	// from: that of formatting, links, mentions, emoji, headings and lists.
	markup = "[]()\\*_~`@#-|:<>"
)

var (
	// linkStart matches a web address at the start of a text, up to the
	// first character that could end it early between angle brackets.
	linkStart = regexp.MustCompile("^https?://[\\pL\\pN._-]+(?::[0-9]+)?(?:[/?#][^\\s<>\"`\\\\|]*)?")
	// listNumber matches what makes a line an item of a numbered list.
	listNumber = regexp.MustCompile(`^( *[0-9]+)(\. )`)
	lineEnds   = strings.NewReplacer("\r\n", "\n", "\r", "\n")
)

// plain writes text so that Fluxer shows it as it is: what comes from a
// Track's title or from someone's command can't format the message, mention
// anyone or hide where a link leads. Web addresses stay links. Text too long
// for one message is cut.
func plain(text string) string {
	var out strings.Builder
	size := 0
	// put adds a piece that must not be cut, unless there is no room for it.
	put := func(piece string) bool {
		n := len(utf16.Encode([]rune(piece)))
		if size+n > messageMax-1 {
			out.WriteString("…")
			return false
		}
		size += n
		out.WriteString(piece)
		return true
	}
	for i, line := range strings.Split(lineEnds.Replace(text), "\n") {
		if i > 0 && !put("\n") {
			return out.String()
		}
		if m := listNumber.FindStringSubmatch(line); m != nil {
			if !put(m[1] + `\` + m[2]) {
				return out.String()
			}
			line = line[len(m[0]):]
		}
		for line != "" {
			piece, rest := nextPiece(line)
			if !put(piece) {
				return out.String()
			}
			line = rest
		}
	}
	return out.String()
}

// nextPiece takes the first link or character off line, which isn't empty,
// and returns it as Fluxer has to get it.
func nextPiece(line string) (piece, rest string) {
	if link := leadingLink(line); link != "" {
		// Between angle brackets, a link ends where it should and its
		// characters mean nothing else.
		return "<" + link + ">", line[len(link):]
	}
	for i := range line {
		if i > 0 {
			piece, rest = line[:i], line[i:]
			break
		}
	}
	if piece == "" {
		piece = line
	}
	if strings.Contains(markup, piece) {
		piece = `\` + piece
	}
	return piece, rest
}

// leadingLink returns the web address line starts with, without the
// punctuation of the sentence around it, or "".
func leadingLink(line string) string {
	link := linkStart.FindString(line)
	for link != "" {
		last := link[len(link)-1]
		if !strings.ContainsRune(".,;:!?'])", rune(last)) ||
			last == ')' && strings.Count(link, "(") >= strings.Count(link, ")") {
			break
		}
		link = link[:len(link)-1]
	}
	if len(link) > linkMax {
		return ""
	}
	return link
}
