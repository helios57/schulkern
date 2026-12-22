package comm

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// The texts people type are plain text (slice 8A.1): stored without control characters and without the marks that turn the reading
// direction, so a link reads as what it is, and shown escaped everywhere.

// MaxMessage is the longest message with a change, a cancellation or a request.
const MaxMessage = 500

// hidden reports the characters that change how the text around them reads without being seen: the bidirectional controls and the
// zero-width space. The joiners of emoji and scripts stay.
func hidden(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F || r == 0x061C || r == 0x200B || r == 0xFEFF
}

// line is a text of one line: every run of blanks is one space.
func line(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case hidden(r):
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s)), " ")
}

// paragraphs is a text of several lines, with "\n" as the line break.
func paragraphs(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case hidden(r) || unicode.IsControl(r):
			return -1
		}
		return r
	}, s))
}

func tooLong(s string, longest int) bool {
	return !utf8.ValidString(s) || utf8.RuneCountInString(s) > longest
}

// message reads the optional message of a command.
func message(s string) (string, error) {
	s = paragraphs(s)
	if tooLong(s, MaxMessage) {
		return "", invalid("message")
	}
	return s, nil
}
