package pdf

import (
	"bytes"
	"slices"
	"testing"

	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// A line in a fixed pitch is never cut, only broken after as many characters as fit, and a document without one has no third font.
func TestMono_breaksAndNeverCuts(t *testing.T) {
	for _, c := range []struct {
		text  string
		width float64
		want  []string
	}{{"", 100, []string{""}}, {"abcdef", 60, []string{"abcdef"}}, {"abcdefg", 60, []string{"abcdef", "g"}}, {"äöü€", 20, []string{"äö", "ü€"}}, {"ab", 1, []string{"a", "b"}}} {
		if got := MonoLines(c.text, c.width, 16.6); !slices.Equal(got, c.want) {
			t.Errorf("%q in %g: %q, want %q", c.text, c.width, got, c.want)
		}
	}
	p, plain := NewPage(), NewPage()
	p.Mono(13, 50, 700, "Il1(0)")
	doc := pdftest.Plain(Compose([]*Page{plain, p}))
	if !bytes.Contains(doc, Literal("Il1(0)")) || !bytes.Contains(doc, []byte("/F5 << /Type /Font /Subtype /Type1 /BaseFont /Courier-Bold")) {
		t.Errorf("the page: %s", doc)
	}
	if bytes.Contains(Compose([]*Page{plain}), []byte("Courier")) {
		t.Error("a document without a line in Courier names the font")
	}
	for text, want := range map[string]bool{"Zoë «1» – €": true, "Łucja": false, "é": false, "a\tb": false, "\u0080": false, "": true} {
		if Printable(text) != want {
			t.Errorf("%q: printable %t", text, !want)
		}
	}
}
