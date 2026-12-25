package lists

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/pdf"
)

// TextRow is a child of a printed list with a longer text about her and a short remark beside it.
type TextRow struct{ Name, Text, Remark string }

// TextSheet is a list of children with a text each, as a feature prints it (feature health, *Diagnosen*, slice 9B.17; REQ-CUST-GOV-072). Its words are
// in the language of the reader already; the heads are those of the three columns, and Foot stands on every page.
type TextSheet struct {
	Title, File string
	Heads       [3]string
	Rows        []TextRow
	// Of is how many children the list has of which Rows are a selection.
	Of int
	// Search is what the page was searched for.
	Search Search
	// Note stands above the children, "" for none.
	Note, Foot string
}

const (
	textName   = 138.0
	textRemark = 100.0
	textSize   = 9.5
	textLead   = 12.0
	textPad    = 5.0
)

// TextsPDF renders the list and returns it with its file name. A long text goes on on the next page, below the name of the child again.
func TextsPDF(ctx context.Context, tx pgx.Tx, now time.Time, userID string, s TextSheet) (name string, data []byte, err error) {
	l, err := ReadLook(ctx, tx, now, userID)
	if err != nil {
		return "", nil, err
	}
	return s.File + "-" + l.Now.Format(time.DateOnly) + ".pdf", l.texts(s), nil
}

func (l Look) texts(s TextSheet) []byte {
	lh := l.Letterhead()
	foot := pdf.Wrap(s.Foot, listWidth, textSize, true, 0)
	bottom := wallFoot + float64(len(foot))*textLead + wallGap
	const words, remark = pdf.Margin + textName, pdf.PageWidth - pdf.Margin - textRemark
	var pages []*pdf.Page
	var page *pdf.Page
	y := 0.0
	turn := func() {
		page = pdf.NewPage()
		pages = append(pages, page)
		y = pdf.PageHeight - pdf.Margin
		if len(pages) == 1 {
			y = l.titled(page, s.Title, l.School.Name+" · "+l.day()+" · "+strings.TrimSuffix(l.count(Export{Children: len(s.Rows), Of: s.Of})+" · "+s.Search.Line(l.Locale), " · "), lh)
			if s.Note != "" {
				for _, t := range pdf.Wrap(s.Note, listWidth, textSize, false, 0) {
					page.TextIn(false, textSize, pdf.Margin, y-textLead+2, listWidth, t)
					y -= textLead
				}
				y -= textPad
			}
		}
		page.Fill(pdf.RGB{R: .9, G: .9, B: .9}, pdf.Margin, y-textLead-4, listWidth, textLead+4)
		page.TextIn(true, listSize, pdf.Margin+3, y-textLead+1, textName-6, s.Heads[0])
		page.TextIn(true, listSize, words, y-textLead+1, remark-words-6, s.Heads[1])
		page.TextIn(true, listSize, remark, y-textLead+1, textRemark-3, s.Heads[2])
		y -= textLead + 4 + textPad
	}
	turn()
	for _, r := range s.Rows {
		names := pdf.Wrap(r.Name, textName-8, textSize, true, 0)
		var text []string
		for _, line := range strings.Split(r.Text, "\n") {
			text = append(text, pdf.Wrap(line, remark-words-8, textSize, false, 0)...)
		}
		// The name and the first lines stay together.
		if y-float64(max(len(names), min(len(text), 3)))*textLead < bottom {
			turn()
		}
		head := func() {
			for i, t := range names {
				page.TextIn(true, textSize, pdf.Margin+3, y-float64(i+1)*textLead+2, textName-8, t)
			}
		}
		head()
		page.TextIn(false, textSize, remark, y-textLead+2, textRemark-3, r.Remark)
		used := 0
		for _, t := range text {
			if y-textLead < bottom {
				turn()
				head()
				used = 0
			}
			page.TextIn(false, textSize, words, y-textLead+2, remark-words-6, t)
			y -= textLead
			used++
		}
		y -= float64(max(0, len(names)-used))*textLead + textPad
		page.Line(pdf.Margin, y+2, pdf.Margin+listWidth, y+2, .4)
	}
	for i, p := range pages {
		at := wallFoot + float64(len(foot)-1)*textLead
		p.Line(pdf.Margin, at+textSize+2, pdf.Margin+listWidth, at+textSize+2, .8)
		for _, t := range foot {
			p.TextIn(true, textSize, pdf.Margin, at, listWidth, t)
			at -= textLead
		}
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}
