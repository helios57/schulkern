package pdf

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"strings"
)

// Margin is the page margin of every printout in points.
const Margin = margin

// Page is one A4 page, portrait unless NewLandscape made it, that a layout draws on with absolute coordinates in points, the origin at the
// bottom left (slice 2E.5: control sheet, week plan, week overview and catalogue). Text is Helvetica or
// Helvetica-Bold, as in Table.
type Page struct {
	b *bytes.Buffer
	// logo is the logo a header on the page draws; nil for none.
	logo image.Image
	// pictures are what the page shows besides, each once: /P1, /P2 and so on.
	pictures []*Picture
	// wide turns the page: its width is the height of a portrait page.
	wide bool
}

// NewPage returns an empty page in portrait.
func NewPage() *Page { return &Page{b: &bytes.Buffer{}} }

// NewLandscape returns an empty page in landscape.
func NewLandscape() *Page { return &Page{b: &bytes.Buffer{}, wide: true} }

// Size is the width and the height of the page.
func (p *Page) Size() (width, height float64) {
	if p.wide {
		return PageHeight, PageWidth
	}
	return PageWidth, PageHeight
}

// Header draws the school's mark, the title, the subtitle and the facts of a printout at the top of the page
// and returns the y below them.
func (p *Page) Header(title, subtitle string, lh Letterhead) float64 {
	p.logo = lh.Logo
	width, height := p.Size()
	return drawHeader(p.b, width, height, title, subtitle, lh)
}

// Text sets one line with its baseline at y; a line that is too wide for the space to the right margin is cut
// with "…".
func (p *Page) Text(bold bool, size, x, y float64, s string) {
	width, _ := p.Size()
	text(p.b, font(bold), size, x, y, Cut(s, width-margin-x, size, bold))
}

// TextIn sets one line cut to the width.
func (p *Page) TextIn(bold bool, size, x, y, width float64, s string) {
	text(p.b, font(bold), size, x, y, Cut(s, width, size, bold))
}

// TextColoured is TextIn in a colour; what follows is black again.
func (p *Page) TextColoured(c RGB, bold bool, size, x, y, width float64, s string) {
	fmt.Fprintf(p.b, "%s %s %s rg\n", num3(c.R), num3(c.G), num3(c.B))
	p.TextIn(bold, size, x, y, width, s)
	fmt.Fprint(p.b, "0 g\n")
}

// TextRight sets one line that ends at x, cut to the width.
func (p *Page) TextRight(bold bool, size, x, y, width float64, s string) {
	s = Cut(s, width, size, bold)
	text(p.b, font(bold), size, x-Measure(s, size, bold), y, s)
}

// TextCentre sets one line centred between x and x+width.
func (p *Page) TextCentre(bold bool, size, x, y, width float64, s string) {
	s = Cut(s, width, size, bold)
	text(p.b, font(bold), size, x+(width-Measure(s, size, bold))/2, y, s)
}

// TextUp sets one line turned 90 degrees counter-clockwise, reading upwards from (x, y), cut to the length.
func (p *Page) TextUp(bold bool, size, x, y, length float64, s string) {
	s = Cut(s, length, size, bold)
	if s == "" {
		return
	}
	fmt.Fprintf(p.b, "BT %s 0 1 -1 0 %s %s Tm ", setFont(font(bold), false, size), num(x), num(y))
	show(p.b, font(bold), size, s)
	fmt.Fprint(p.b, " ET\n")
}

// Stamp sets a word in light grey from the bottom left to the top right across the page, as the first thing on it, so the text stands on top.
func (p *Page) Stamp(s string) {
	const size, cos, sin = 110.0, 0.5736, 0.8192 // 55 degrees
	w := Measure(s, size, true)
	x, y := PageWidth/2-w/2*cos+size*0.35*sin, PageHeight/2-w/2*sin-size*0.35*cos
	fmt.Fprintf(p.b, "0.900 g BT %s %.4f %.4f %.4f %.4f %s %s Tm ", setFont("F2", false, size), cos, sin, -sin, cos, num(x), num(y))
	show(p.b, "F2", size, s)
	fmt.Fprint(p.b, " ET 0 g\n")
}

// Fill paints a rectangle (x, y is its bottom left corner).
func (p *Page) Fill(c RGB, x, y, w, h float64) {
	fmt.Fprintf(p.b, "%s %s %s rg %s %s %s %s re f 0 g\n", num3(c.R), num3(c.G), num3(c.B), num(x), num(y), num(w), num(h))
}

// Box strokes a rectangle in black.
func (p *Page) Box(x, y, w, h, line float64) {
	fmt.Fprintf(p.b, "%s w %s %s %s %s re S\n", num(line), num(x), num(y), num(w), num(h))
}

// Frame strokes a rectangle in a colour; the strokes that follow are black again.
func (p *Page) Frame(c RGB, x, y, w, h, line float64) {
	fmt.Fprintf(p.b, "%s %s %s RG %s w %s %s %s %s re S 0 G\n", num3(c.R), num3(c.G), num3(c.B), num(line), num(x), num(y), num(w), num(h))
}

// Line strokes a line in black.
func (p *Page) Line(x1, y1, x2, y2, line float64) {
	fmt.Fprintf(p.b, "%s w %s %s m %s %s l S\n", num(line), num(x1), num(y1), num(x2), num(y2))
}

// Grey sets the grey of the text and strokes that follow (0 black, 1 white).
func (p *Page) Grey(g float64) { fmt.Fprintf(p.b, "%s g %s G\n", num3(g), num3(g)) }

// Footer writes the footer line (the print time and the page n of m) from the letterhead.
func (p *Page) Footer(lh Letterhead, n, m int) {
	if lh.Footer == "" {
		return
	}
	width, _ := p.Size()
	fmt.Fprint(p.b, "0.4 g\n")
	text(p.b, "F1", 8, margin, 24, fitAt(lh.Footer, width-2*margin-120, 8))
	if lh.PageOf != "" {
		s := strings.NewReplacer("{n}", fmt.Sprint(n), "{m}", fmt.Sprint(m)).Replace(lh.PageOf)
		text(p.b, "F1", 8, width-margin-Width(s, 8), 24, s)
	}
	fmt.Fprint(p.b, "0 g\n")
}

// Compose returns the pages as a PDF document.
func Compose(pages []*Page) []byte { return ComposeAbout(pages, About{}) }

// ComposeAbout returns the pages as a document that says its title and its language. Its pictures are in memory (Picture.JPEG); Write takes others too.
func ComposeAbout(pages []*Page, about About) []byte {
	var out bytes.Buffer
	_ = Write(&out, pages, about) // a bytes.Buffer never fails
	return out.Bytes()
}

// Write writes the pages as a document, one part after the other, so a large one never stands in the memory as a whole.
func Write(w io.Writer, pages []*Page, about About) error {
	bufs, logos, pictures, wide := make([]*bytes.Buffer, len(pages)), make([]image.Image, len(pages)), make([][]*Picture, len(pages)), make([]bool, len(pages))
	// A page without a header has the logo of the one before it, the pages before the first header that of the header.
	var logo image.Image
	for _, p := range pages {
		if p.logo != nil {
			logo = p.logo
			break
		}
	}
	for i, p := range pages {
		if p.logo != nil {
			logo = p.logo
		}
		bufs[i], logos[i], pictures[i], wide[i] = p.b, logo, p.pictures, p.wide
	}
	return assemble(w, bufs, logos, pictures, wide, about)
}

func font(bold bool) string {
	if bold {
		return "F2"
	}
	return "F1"
}

// boldFactor is how much wider Helvetica-Bold sets than Helvetica (as the header rows of Table assume).
const boldFactor = 1.08

// Measure is the width of a line in points; bold is measured with a margin, as Table does.
func Measure(s string, size float64, bold bool) float64 {
	w := Width(s, size)
	if bold {
		w *= boldFactor
	}
	return w
}

// Cut shortens a line to the width with "…".
func Cut(s string, width, size float64, bold bool) string {
	if Measure(s, size, bold) <= width {
		return s
	}
	runes := []rune(s)
	for n := len(runes) - 1; n > 0; n-- {
		cut := strings.TrimRight(string(runes[:n]), " ") + "…"
		if Measure(cut, size, bold) <= width {
			return cut
		}
	}
	return "…"
}

// Wrap breaks a text into lines of at most the width at the size; a word wider than the width is cut. At most
// maxLines lines are returned (0 for any number): the last one ends in "…" when text was left out.
func Wrap(s string, width, size float64, bold bool, maxLines int) []string {
	var lines []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		cur := ""
		for _, w := range words {
			try := w
			if cur != "" {
				try = cur + " " + w
			}
			if Measure(try, size, bold) <= width {
				cur = try
				continue
			}
			if cur != "" {
				lines = append(lines, cur)
			}
			// A word wider than the line is broken after as many letters as fit.
			for Measure(w, size, bold) > width && len([]rune(w)) > 1 {
				n := 1
				for n < len([]rune(w)) && Measure(string([]rune(w)[:n+1]), size, bold) <= width {
					n++
				}
				lines = append(lines, string([]rune(w)[:n]))
				w = string([]rune(w)[n:])
			}
			cur = w
		}
		if cur != "" || len(words) == 0 {
			lines = append(lines, cur)
		}
	}
	for i, l := range lines {
		lines[i] = Cut(l, width, size, bold)
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = Cut(lines[maxLines-1]+" …", width, size, bold)
	}
	return lines
}

// num3 writes a colour channel with three decimals.
func num3(f float64) string {
	return fmt.Sprintf("%.3f", f)
}
