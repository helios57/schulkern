package letters

import (
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The page: A4 portrait with the address where the window of an envelope is (right side, 52 mm from the top), the place and date, the title, the text, and the signature with
// name and function, which stay together.
const (
	millimetre    = 72 / 25.4
	addressLeft   = 118 * millimetre
	addressTop    = pdf.PageHeight - 52*millimetre
	addressWidth  = pdf.PageWidth - addressLeft - pdf.Margin
	addressLine   = 14.0
	textSize      = 11.0
	textLine      = 15.0
	textWidth     = pdf.PageWidth - 2*pdf.Margin
	pageBottom    = 60.0
	signWidth     = 50 * millimetre
	signHeight    = 20 * millimetre
	signGap       = 14.0
	afterAddress  = 6*addressLine + 30
	afterDate     = 34.0
	addressLines  = 6
	addressLength = 70
)

// paper is what a letter is printed from.
type paper struct {
	address, title, body, dateline, name, function string
	signature                                      *pdf.Picture
}

// print makes the file in the language of the letter, with the logo and the colour of the school.
func (x paper) print(look lists.Look, l i18n.Locale) []byte {
	look.Locale = l
	head := look.Letterhead()
	head.Footer = look.School.Name
	var pages []*pdf.Page
	var page *pdf.Page
	var y float64
	next := func() {
		page = pdf.NewPage()
		y = page.Header(look.School.Name, "", head) - 24
		pages = append(pages, page)
	}
	line := func(bold bool, size, height float64, s string) {
		if y-height < pageBottom {
			next()
		}
		y -= height
		page.Text(bold, size, pdf.Margin, y, s)
	}
	next()
	for i, s := range strings.Split(x.address, "\n") {
		page.TextIn(false, textSize, addressLeft, addressTop-float64(i+1)*addressLine, addressWidth, s)
	}
	y = addressTop - afterAddress
	line(false, textSize, textLine, x.dateline)
	y -= afterDate - textLine
	for _, s := range pdf.Wrap(x.title, textWidth, 13, true, 0) {
		line(true, 13, 17, s)
	}
	y -= 10
	for _, s := range pdf.Wrap(x.body, textWidth, textSize, false, 0) {
		if s == "" {
			y -= textLine * 0.7
			continue
		}
		line(false, textSize, textLine, s)
	}
	if y-signGap-signHeight-2*textLine < pageBottom {
		next()
	}
	y -= signGap + signHeight
	if p := x.signature; p != nil {
		scale := min(signWidth/float64(p.Width), signHeight/float64(p.Height))
		page.Picture(p, pdf.Margin, y, float64(p.Width)*scale, float64(p.Height)*scale)
	}
	line(false, textSize, textLine, x.name)
	line(false, textSize, textLine, x.function)
	if len(pages) > 1 {
		for i, p := range pages {
			p.Footer(head, i+1, len(pages))
		}
	}
	return pdf.ComposeAbout(pages, pdf.About{Title: x.title, Language: string(l)})
}

// dateline is the place and the date: "Spielhausen, 14. Januar 2027".
func dateline(l i18n.Locale, place string, on time.Time) string {
	if place == "" {
		return say(l, i18n.LetterDateAlone, "date", day(l, on))
	}
	return say(l, i18n.LetterPlaceDate, "place", place, "date", day(l, on))
}
