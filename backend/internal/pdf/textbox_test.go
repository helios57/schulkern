package pdf

import (
	"strings"
	"testing"
)

// A heading and the box below it on a page that has so much left: the pages, and where the box ends.
func underHeading(b *TextBox, left float64) (pages []*Page, end float64) {
	const above, foot, width = 40.0, 56.0, 400.0
	top := PageHeight - Margin
	begin := func() (*Page, float64) {
		pages = append(pages, NewPage())
		return pages[len(pages)-1], top
	}
	p, y := begin()
	y = foot + left
	if left < b.Room(width, above, 0, top-foot) {
		p, y = begin()
	}
	p.Text(true, 10, Margin, y-10, "Heading")
	return pages, b.Draw(p, Margin, y-above, width, foot, begin)
}

func has(p *Page, text string) bool { return strings.Contains(p.b.String(), text) }

func boxOf(lines int) *TextBox {
	b := &TextBox{Title: "Boxtitle"}
	for range lines {
		b.Blocks = append(b.Blocks, TextBlock{Runs: []TextRun{{Text: "Line"}}})
	}
	return b
}

// A box goes to the next page together with its heading, and never leaves it alone at the end of a page. One that is too high for a page with its
// heading begins right below it, where there is room, and goes on after it.
func TestTextBox_breaksPages(t *testing.T) {
	page := PageHeight - Margin - 56
	small, high := boxOf(5), boxOf(200)
	almost := boxOf(56) // fits on a page of its own, but not below its heading
	if h := heightOf(almost.lines(400)); h > page || h+40 <= page {
		t.Fatalf("the box is %.0f high, a page %.0f", h, page)
	}
	for name, tc := range map[string]struct {
		box          *TextBox
		left         float64
		pages, title int // how many pages, and on which the box begins
	}{
		"fits":                           {small, 300, 1, 0},
		"goes along with its heading":    {small, 100, 2, 1},
		"higher than a page":             {high, 400, 4, 0},
		"higher than a page, no room":    {high, 60, 5, 1},
		"too high only with its heading": {almost, 400, 2, 0},
	} {
		t.Run(name, func(t *testing.T) {
			pages, end := underHeading(tc.box, tc.left)
			if len(pages) != tc.pages {
				t.Fatalf("%d pages, want %d", len(pages), tc.pages)
			}
			for i, p := range pages {
				if has(p, "Boxtitle") != (i == tc.title) || has(p, "Heading") != (i == tc.title) {
					t.Errorf("page %d: the box begins on it: %v, the heading stands on it: %v", i, has(p, "Boxtitle"), has(p, "Heading"))
				}
			}
			if end < 56 {
				t.Errorf("it ends at %.0f, below the foot", end)
			}
		})
	}
}

// What belongs below the box comes along while a page holds it all; without a box the heading keeps only that.
func TestTextBox_room(t *testing.T) {
	b := boxOf(5)
	h := heightOf(b.lines(400))
	for _, tc := range []struct{ got, want float64 }{
		{b.Room(400, 40, 30, 700), 70 + h}, {b.Room(400, 40, 900, 700), 700}, {(*TextBox)(nil).Room(400, 40, 30, 700), 70}, {(*TextBox)(nil).Room(400, 40, 900, 700), 700},
	} {
		if tc.got != tc.want {
			t.Errorf("%.1f, want %.1f", tc.got, tc.want)
		}
	}
	if r := boxOf(200).Room(400, 40, 30, 700); r < 60 || r > 120 {
		t.Errorf("a high box asks for %.1f", r)
	}
}

// Bold words, a list and a word wider than a line stay inside the frame.
func TestTextBox_lines(t *testing.T) {
	b := &TextBox{Title: "T", Blocks: []TextBlock{{Runs: []TextRun{{Text: "one "}, {Text: "two", Bold: true}, {Text: "three four"}}}, {Bullet: true, Runs: []TextRun{{Text: strings.Repeat("x", 300)}}}}}
	lines := b.lines(200)
	for _, l := range lines {
		w := l.dent
		for _, r := range l.runs {
			w += Measure(r.Text, boxSize, r.Bold)
		}
		if w > 200-2*boxPad {
			t.Errorf("a line is %.0f wide: %v", w, l.runs)
		}
	}
	if len(lines) < 5 || !lines[2].bullet || lines[3].bullet || len(lines[1].runs) != 3 || lines[1].runs[1] != (TextRun{"two", true}) {
		t.Errorf("%+v", lines)
	}
}
