package pdf

import "strings"

// TextRun is a piece of a line, in bold or not.
type TextRun struct {
	Text string
	Bold bool
}

// TextBlock is a paragraph, or a point of a list.
type TextBlock struct {
	Bullet bool
	Runs   []TextRun
}

// TextBox is a text of the school in small print with a frame around it, below or beside what it explains.
type TextBox struct {
	Title  string
	Blocks []TextBlock
}

const (
	boxSize = 7.5
	boxLead = 9.5
	boxPad  = 8.0
	boxGap  = 3.0
	boxDent = 10.0
)

// boxLine is a line of a box; gap is the space above it.
type boxLine struct {
	runs   []TextRun
	dent   float64
	bullet bool
	gap    float64
}

// wrapRuns breaks the runs of a paragraph into lines. A word can go on in the next run: only a space ends it.
func wrapRuns(runs []TextRun, width float64) [][]TextRun {
	var words [][]TextRun
	open := false
	for _, r := range runs {
		text := strings.NewReplacer("\n", " ", "\t", " ").Replace(r.Text)
		for i, part := range strings.Split(text, " ") {
			if i > 0 {
				open = false
			}
			if part == "" {
				continue
			}
			if open {
				last := len(words) - 1
				words[last] = append(words[last], TextRun{part, r.Bold})
			} else {
				words = append(words, []TextRun{{part, r.Bold}})
			}
			open = true
		}
	}
	return layWords(words, width)
}

func layWords(words [][]TextRun, width float64) [][]TextRun {
	var lines [][]TextRun
	var line []TextRun
	// Neighbours of one weight are one piece of text, so a sentence can be found and copied.
	put := func(text string, bold bool) {
		if n := len(line); n > 0 && line[n-1].Bold == bold {
			line[n-1].Text += text
			return
		}
		line = append(line, TextRun{text, bold})
	}
	used, space := 0.0, Measure(" ", boxSize, false)
	for _, word := range words {
		w := 0.0
		for _, r := range word {
			w += Measure(r.Text, boxSize, r.Bold)
		}
		if used > 0 && used+space+w > width {
			lines, line, used = append(lines, line), nil, 0
		}
		if used > 0 {
			put(" ", line[len(line)-1].Bold)
			used += space
		}
		for _, r := range word {
			// Only a word wider than a whole line is cut into pieces.
			for _, piece := range Wrap(r.Text, width, boxSize, r.Bold, 0) {
				n := Measure(piece, boxSize, r.Bold)
				if used > 0 && used+n > width {
					lines, line, used = append(lines, line), nil, 0
				}
				put(piece, r.Bold)
				used += n
			}
		}
	}
	if len(line) > 0 {
		lines = append(lines, line)
	}
	return lines
}

func (b *TextBox) lines(width float64) []boxLine {
	room := width - 2*boxPad
	var out []boxLine
	for _, l := range wrapRuns([]TextRun{{b.Title, true}}, room) {
		out = append(out, boxLine{runs: l})
	}
	for _, x := range b.Blocks {
		dent := 0.0
		if x.Bullet {
			dent = boxDent
		}
		for i, l := range wrapRuns(x.Runs, room-dent) {
			line := boxLine{runs: l, dent: dent, bullet: x.Bullet && i == 0}
			if i == 0 && len(out) > 0 {
				line.gap = boxGap
			}
			out = append(out, line)
		}
	}
	return out
}

func heightOf(lines []boxLine) float64 {
	h := 2 * boxPad
	for _, l := range lines {
		h += boxLead + l.gap
	}
	return h
}

// Height is how much of a page the whole box takes.
func (b *TextBox) Height(width float64) float64 { return heightOf(b.lines(width)) }

// Room is how much of a page has to be left for a heading that takes above, the box right below it and what goes with them below the box, so that no
// heading stands alone at the end of a page. page is how much a whole page holds: what is below comes along only if it fits as well, and when the heading
// and the box do not fit on one page, a few lines are enough to begin. nil: there is no box.
func (b *TextBox) Room(width, above, below, page float64) float64 {
	if b != nil {
		lines := b.lines(width)
		if h := above + heightOf(lines); h > page {
			return above + heightOf(lines[:min(3, len(lines))])
		} else {
			above = h
		}
	}
	return min(above+below, page)
}

// Draw draws the box from y down and returns where it ends. It begins right there, because its heading has asked for Room; what does not fit above foot
// goes on on the next page. next begins a page and returns it with its upper edge.
func (b *TextBox) Draw(p *Page, x, y, width, foot float64, next func() (*Page, float64)) float64 {
	lines := b.lines(width)
	for len(lines) > 0 {
		n := len(lines)
		for n > 1 && y-heightOf(lines[:n]) < foot {
			n--
		}
		h := heightOf(lines[:n])
		p.Frame(RGB{R: 0.55, G: 0.55, B: 0.55}, x, y-h, width, h, 0.6)
		at := y - boxPad
		for _, l := range lines[:n] {
			at -= boxLead + l.gap
			left := x + boxPad + l.dent
			if l.bullet {
				p.Text(false, boxSize, left-boxDent+2, at+2, "•")
			}
			for _, r := range l.runs {
				p.Text(r.Bold, boxSize, left, at+2, r.Text)
				left += Measure(r.Text, boxSize, r.Bold)
			}
		}
		if y, lines = y-h, lines[n:]; len(lines) > 0 {
			p, y = next()
		}
	}
	return y
}
