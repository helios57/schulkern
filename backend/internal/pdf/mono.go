package pdf

import (
	"bytes"
	"fmt"
)

// monoFont is Courier-Bold, whose l, I and 1 differ, for what somebody types off the paper: a user name, a password. A document has it only when a
// page sets a line in it.
const monoFont = "/F5 "

// monoWidth is the width of every Courier character (units of 1/1000 em).
const monoWidth = 600

// Mono sets one line in Courier-Bold. It is never cut: a text that may be longer than its line goes through MonoLines first, and one with other
// characters than Printable knows must not come here.
func (p *Page) Mono(size, x, y float64, s string) {
	var b []byte
	for _, r := range s {
		c, _ := code(r)
		b = append(b, c)
	}
	fmt.Fprintf(p.b, "BT %s%s Tf %s %s Td (%s) Tj ET\n", monoFont, num(size), num(x), num(y), escape(b))
}

// MonoLines breaks a text into the lines Mono sets within the width, after exactly as many characters as fit; one line for an empty text.
func MonoLines(s string, width, size float64) []string {
	n := max(1, int(width*1000/(monoWidth*size)))
	runes := []rune(s)
	var lines []string
	for len(runes) > n {
		lines, runes = append(lines, string(runes[:n])), runes[n:]
	}
	return append(lines, string(runes))
}

// Printable reports whether Mono has every character of the text itself: a password is never written with a letter that is only near.
func Printable(s string) bool {
	for _, r := range s {
		if _, ok := code(r); !ok || r < 0x20 {
			return false
		}
	}
	return true
}

// monoResource is the entry of Courier-Bold among the fonts of the pages; "" when no page sets a line in it.
func monoResource(pages []*bytes.Buffer) string {
	for _, p := range pages {
		if bytes.Contains(p.Bytes(), []byte(monoFont)) {
			return " " + monoFont + "<< /Type /Font /Subtype /Type1 /BaseFont /Courier-Bold /Encoding /WinAnsiEncoding >>"
		}
	}
	return ""
}
