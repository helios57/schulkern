package pdf

// StatusRow is a line of the table of a student's modules: the title and four narrow columns, one for each way a module ended. The yearly evaluation
// and the enclosure of the year report draw it alike.
type StatusRow struct {
	// X and Width place the row, Cell is the width of each of the four columns.
	X, Width, Cell float64
	Size, Lead     float64
}

// lastCol is what the fourth column takes more: it has the longest heading.
const lastCol = 10.0

func (r StatusRow) room() float64 { return r.Width - 4*r.Cell - lastCol }

func (r StatusRow) lines(title string, bold bool) []string {
	return Wrap(title, r.room()-4, r.Size, bold, 2)
}

// Height is how much of the page the row takes.
func (r StatusRow) Height(title string, bold bool) float64 {
	return float64(max(1, len(r.lines(title, bold))))*r.Lead + 1.5
}

// Draw draws the row with its line below and returns its height; y is its upper edge. What was not completed stands in bold.
func (r StatusRow) Draw(p *Page, y float64, title string, cells [4]string, bold bool) float64 {
	for i, line := range r.lines(title, bold) {
		p.TextIn(bold, r.Size, r.X, y-r.Size-float64(i)*r.Lead, r.room()-4, line)
	}
	for i, c := range cells {
		right := r.X + r.room() + float64(i+1)*r.Cell
		if i == 3 {
			right += lastCol
		}
		p.TextRight(bold || (i == 3 && c != ""), r.Size, right, y-r.Size, r.Cell+12, c)
	}
	h := r.Height(title, bold)
	p.Line(r.X, y-h, r.X+r.Width, y-h, 0.25)
	return h
}
