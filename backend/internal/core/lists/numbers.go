package lists

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// What a feature with a list of the children of its own asks for (feature comm, *Telefonnummern zum Abmachen*, slice 9B.8): the children a viewer finds,
// the filter by site and level with her kept choice (REQ-CUST-GOV-050), and the page with the numbers.

// Enrolled returns the children of today whom the viewer finds on a list with the action, in the summer those of the year that ended last.
func (r Reader) Enrolled(ctx context.Context, db people.Querier, v Viewer, action authz.Action) (Seen, error) {
	day, err := notify.EnrolledDay(ctx, db, r.today())
	if err != nil {
		return Seen{}, err
	}
	return r.students(ctx, db, day, v, action)
}

// Head is the filter of a list with the choice the person keeps for it.
func (r Reader) Head(ctx context.Context, db people.Querier, userID, list string, seen Seen) (*corev1.ListHead, error) {
	return r.head(ctx, db, userID, list, seen)
}

// NumberGroup is a heading of the page with numbers and the children below it.
type NumberGroup struct {
	Name string
	Rows []NumberRow
}

// NumberRow is a child with a few numbers, each a label and a number.
type NumberRow struct {
	Name    string
	Numbers [][2]string
}

// NumbersPDF renders a list of children with their numbers and the day, in the language of the reader, and returns it with its file name. The site and
// the place (a level or a class) stand in the title, each "" for none; the groups have a heading when there are several.
func NumbersPDF(ctx context.Context, tx pgx.Tx, now time.Time, userID, site, place string, groups []NumberGroup) (name string, data []byte, err error) {
	l, err := ReadLook(ctx, tx, now, userID)
	if err != nil {
		return "", nil, err
	}
	var where []string
	if site != "" {
		where = append(where, l.t(i18n.ListNumbersSite, map[string]string{"site": site}))
	}
	if place != "" {
		where = append(where, place)
	}
	title := l.t(i18n.ListNumbersTitle, nil)
	if len(where) > 0 {
		title += " – " + strings.Join(where, ", ")
	}
	return l.t(i18n.ListNumbersFile, nil) + "-" + l.Now.Format(time.DateOnly) + ".pdf", l.numbersPage(title, groups), nil
}

func (l Look) numbersPage(title string, groups []NumberGroup) []byte {
	const size, lead, pad, labels = 10.0, 13.0, 5.0, listWidth * .42
	lh := l.Letterhead()
	var pages []*pdf.Page
	var page *pdf.Page
	y, children := 0.0, 0
	for _, g := range groups {
		children += len(g.Rows)
	}
	// need starts a new page when the next block does not fit: a child is never split, and a heading keeps its first child.
	need := func(height float64) {
		if page != nil && y-height >= pdf.Margin {
			return
		}
		page = pdf.NewPage()
		pages = append(pages, page)
		y = pdf.PageHeight - pdf.Margin
		if len(pages) == 1 {
			y = l.titled(page, title, l.School.Name+" · "+l.t(i18n.ListAsOf, map[string]string{"date": l.day()})+" · "+l.children(children), lh)
		}
	}
	height := func(r NumberRow) float64 { return float64(max(1, len(r.Numbers)))*lead + pad }
	need(lead)
	for _, g := range groups {
		if len(groups) > 1 && len(g.Rows) > 0 {
			need(lead + 9 + height(g.Rows[0]))
			page.TextIn(true, 12, pdf.Margin, y-lead, listWidth, g.Name)
			y -= lead + 9
		}
		for _, r := range g.Rows {
			need(height(r))
			page.TextIn(true, size, pdf.Margin, y-lead+2, labels-8, r.Name)
			for i, n := range r.Numbers {
				at := y - float64(i+1)*lead + 2
				page.TextIn(false, size, pdf.Margin+labels, at, listWidth-labels-120, n[0])
				page.TextIn(true, size, pdf.PageWidth-pdf.Margin-115, at, 115, FormatPhone(n[1]))
			}
			y -= height(r)
			page.Line(pdf.Margin, y+1, pdf.PageWidth-pdf.Margin, y+1, .4)
		}
	}
	for i, p := range pages {
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}
