package pdf

// The first part of a yearly evaluation: its figures, a line per epoch and the sums by subject, in the colours of the school and of the subjects. The
// evaluation itself and the enclosure of the year report draw them alike (REQ-CUST-ACAD-019, -078).

// Figure is a box with one number.
type Figure struct{ Label, Value, Text string }

// Span is the line of an epoch: its name and days, the two lines at the right, and a bar as long as Length of the longest one, filled up to Done.
// Without a Length there is no bar.
type Span struct {
	Name, Days, First, Second string
	Length, Done              float64
}

// Bar is the sum of a subject: a bar as long as Track of the longest one in the light colour, filled up to Fill in the strong one.
type Bar struct {
	Name, Value   string
	Track, Fill   float64
	Light, Strong RGB
}

const (
	// SpanHeight is the height of the line of an epoch, BarHeight that of a subject.
	SpanHeight = 27.0
	BarHeight  = 17.0
)

// Soft is a colour mixed with white, for a surface that black text stands on.
func Soft(c RGB) RGB {
	const share = 0.13
	mix := func(v float64) float64 { return 1 - share*(1-v) }
	return RGB{R: mix(c.R), G: mix(c.G), B: mix(c.B)}
}

const figureGap = 10.0

func figureWidth(list []Figure, width float64) float64 {
	return (width - float64(len(list)-1)*figureGap) / float64(len(list))
}

// FiguresHeight is how high the boxes of the figures are.
func FiguresHeight(list []Figure, width float64) float64 {
	most, w := 1, figureWidth(list, width)
	for _, f := range list {
		most = max(most, len(Wrap(f.Text, w-14, 8.5, false, 2)))
	}
	return 43 + float64(most)*10
}

// Figures draws the boxes side by side; y is their upper edge.
func (p *Page) Figures(accent RGB, x, y, width float64, list []Figure) {
	w, height := figureWidth(list, width), FiguresHeight(list, width)
	for _, f := range list {
		p.Fill(Soft(accent), x, y-height, w, height)
		p.Fill(accent, x, y-height, 3, height)
		p.TextIn(false, 8.5, x+10, y-14, w-14, f.Label)
		p.TextColoured(accent, true, 16, x+10, y-32, w-14, f.Value)
		for n, l := range Wrap(f.Text, w-14, 8.5, false, 2) {
			p.TextIn(false, 8.5, x+10, y-46-float64(n)*10, w-14, l)
		}
		x += w + figureGap
	}
}

// Span draws the line of an epoch; y is its lower edge, and shaded lines stand on the soft colour.
func (p *Page) Span(accent RGB, x, y, width float64, s Span, shaded bool) {
	const name, value, pad = 120.0, 178.0, 8.0
	if shaded {
		p.Fill(Soft(accent), x, y, width, SpanHeight)
	}
	p.TextColoured(accent, true, 10, x+pad, y+15, name-pad, s.Name)
	p.TextIn(false, 8, x+pad, y+5, name-pad, s.Days)
	right := x + width - pad
	p.TextRight(true, 9.5, right, y+15, value, s.First)
	p.TextRight(false, 8, right, y+5, value, s.Second)
	if s.Length <= 0 {
		return
	}
	room := (width - name - value - 2*pad) * s.Length
	p.Fill(RGB{R: 1, G: 1, B: 1}, x+name+pad, y+9, room, 9)
	if s.Done > 0 {
		p.Fill(accent, x+name+pad, y+9, room*s.Done, 9)
	}
	p.Frame(accent, x+name+pad, y+9, room, 9, 0.6)
}

// Bar draws the sum of a subject; y is its lower edge.
func (p *Page) Bar(x, y, width float64, b Bar) {
	const name, value = 130.0, 90.0
	p.TextIn(false, 9, x, y+5, name-6, b.Name)
	p.TextRight(false, 9, x+width, y+5, value, b.Value)
	if b.Track <= 0 {
		return
	}
	room := (width - name - value - 8) * b.Track
	p.Fill(b.Light, x+name, y+3, room, 10)
	if b.Fill > 0 {
		p.Fill(b.Strong, x+name, y+3, room*b.Fill, 10)
	}
}
