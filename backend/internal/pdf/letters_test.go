package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// REQ-TECH-SYS-009, ADR-14: a name prints with its own letters, whatever language it is from; what Helvetica lacks becomes the nearest letter.
func TestLetters(t *testing.T) {
	line := func(s string) string {
		var b bytes.Buffer
		show(&b, "F1", 9, s)
		return b.String()
	}
	for s, want := range map[string]string{
		"Zoé Müller":             "(Zo\xe9 M\xfcller) Tj",
		"Šimek Žižka œ ‹x›":      "(\x8aimek \x8ei\x9eka \x9c \x8bx\x9b) Tj",
		"Zoe\u0301 Mu\u0308ller": "(Zo\xe9 M\xfcller) Tj",
		"e\u0323a":               "(ea) Tj",
		"\u0301a":                "(a) Tj",
		"Ĉapek":                  "(Capek) Tj",
		"Nguyễn Ơn ẞ":            "(Nguyen On SS) Tj",
		"a\u202fb\u200bc−d":      "(a bc\x96d) Tj",
		"Иван Щукин, Χρήστος":    "(Ivan Shchukin, Christos) Tj",
		"Müller-Əliyev, cœur":    "(M\xfcller-Eliyev, c\x9cur) Tj",
		"ǅemal Ḥasan Ǻse":        "(D\x9eemal Hasan Ase) Tj",
		"漢 ✓":                    "(? ?) Tj",
	} {
		if got := line(s); got != want {
			t.Errorf("%s: %q, want %q", s, got, want)
		}
	}
	// Other letters stand in the second face, and the line goes back to the first.
	code := func(r rune) string { return string([]byte{extraCode[r]}) }
	if got, want := line("Ivić Kos"), "(Ivi) Tj /F3 9 Tf ("+code('ć')+") Tj /F1 9 Tf ( Kos) Tj"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if line("Ivic\u0301") != line("Ivić") || line("Ț") != line("Ţ") {
		t.Error("an accent of its own, or the comma below, prints as another letter")
	}
	for _, block := range [][2]rune{{0xa0, 0x24f}, {0x386, 0x386}, {0x391, 0x3a1}, {0x3a3, 0x3ce}, {0x400, 0x45f}, {0x1e00, 0x1eff}} {
		for r := block[0]; r <= block[1]; r++ {
			if got := line(string(r)); strings.Contains(got, "?") {
				t.Errorf("%c (%U) has no letter", r, r)
			}
		}
	}
	if a, b := Width("Łódź", 10), Width("Lodz", 10); a <= 0 || a > b*1.1 || a < b*0.8 {
		t.Errorf("the width of Łódź is %v, of Lodz %v", a, b)
	}
}

// The names of a list: each letter in its own form, found by its literal in the document, and never a question mark.
func TestNames(t *testing.T) {
	for _, name := range []string{"Jovanović", "Dvořák", "Yıldız", "Šarić", "Müller-Łukasz", "cœur"} {
		p := NewPage()
		p.TextIn(false, 9, Margin, 700, 200, name)
		p.TextRight(true, 9, Margin, 680, 200, name)
		got := pdftest.Plain(Compose([]*Page{p}))
		if n := bytes.Count(got, Literal(name)); n != 2 || bytes.Contains(got, []byte("?")) {
			t.Errorf("%s stands %d times, want 2 without a question mark", name, n)
		}
		letters := 0
		for _, r := range runs(name) {
			letters += len(r.b)
		}
		if want := len([]rune(name)); letters != want {
			t.Errorf("%s: %d letters, want %d", name, letters, want)
		}
	}
}

// The name of a file has the bare letters of a name.
func TestPlain(t *testing.T) {
	for s, want := range map[string]string{"Dvořák": "Dvorak", "Zoé Müller": "Zoe Muller", "Yıldız Łukasz": "Yildiz Lukasz", "Jovanovic\u0301": "Jovanovic", "cœur ß 2026/27": "coeur ss 2026/27",
		"Nguyễn Şahin": "Nguyen Sahin", "Иван": "Ivan"} {
		if got := Plain(s); got != want {
			t.Errorf("%s: %q, want %q", s, got, want)
		}
	}
	for _, x := range extra {
		if got := Plain(string(x.letter)); got == "" || got[0] > 0x7f || got == "?" {
			t.Errorf("%c: %q", x.letter, got)
		}
	}
}

// A document has the second faces only when a line needs them, and says its title and its language when it is told to.
func TestComposeAbout(t *testing.T) {
	draw := func(s string) []byte {
		p := NewPage()
		p.Text(true, 12, Margin, 700, s)
		p.TextUp(false, 9, Margin, 500, 200, s)
		return ComposeAbout([]*Page{p}, About{Title: "Jahresbericht " + s, Language: "de-CH"})
	}
	plain, wide := draw("Müller"), draw("Kovač")
	for _, doc := range [][]byte{plain, wide, Compose([]*Page{NewPage()})} {
		checkStructure(t, doc, 1)
	}
	if bytes.Contains(plain, []byte("/F3")) || !bytes.Contains(wide, []byte("/F3 7 0 R /F4 8 0 R")) || !bytes.Contains(wide, []byte("/ccaron")) {
		t.Error("the faces for other letters are not where they belong")
	}
	if got := pdftest.Plain(wide); bytes.Count(got, Literal("Kovač")) != 2 || bytes.Contains(plain, []byte("/Encoding << ")) {
		t.Error("the other letters are not set")
	}
	title := "<FEFF"
	for _, r := range "Jahresbericht Kovač" {
		title += fmt.Sprintf("%04X", r)
	}
	if !bytes.Contains(wide, []byte("/Title "+title+">")) || !bytes.Contains(wide, []byte("/Lang (de-CH)")) {
		t.Error("the document does not say what it is")
	}
}
