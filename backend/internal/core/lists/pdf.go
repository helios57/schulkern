package lists

import (
	"context"
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// Look is what a printed list needs besides its content: the language of the reader, the school with its colour and logo, and the time.
type Look struct {
	Locale i18n.Locale
	School settings.School
	// ThemeCSS is the school's theme.
	ThemeCSS string
	Logo     image.Image
	Now      time.Time
}

// ReadLook reads what a printout looks like for its reader: her language, the school and its colours.
func ReadLook(ctx context.Context, db settings.DB, now time.Time, userID string) (Look, error) {
	l := Look{Now: now.In(clock.Zurich)}
	var tag string
	if err := db.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, userID).Scan(&tag); err != nil {
		return l, fmt.Errorf("lists: reading the language: %w", err)
	}
	l.Locale = i18n.Parse(tag)
	var err error
	if l.School, err = settings.ReadSchool(ctx, db); err != nil {
		return l, err
	}
	if l.ThemeCSS, err = settings.ThemeCSS(ctx, db); err != nil {
		return l, err
	}
	l.Logo, err = settings.LogoImage(ctx, db)
	return l, err
}

func (l Look) t(text i18n.Key, params map[string]string) string {
	return i18n.T(l.Locale, text, params)
}

func (l Look) day() string { return l.Now.Format("02.01.2006") }

// asOf is the day the file was made on, with the words that a year in preparation needs.
func (l Look) asOf(e Export) string {
	key := i18n.ListAsOf
	if e.prepared {
		key = i18n.ListPrepared
	}
	return l.t(key, map[string]string{"date": l.day()})
}

func (l Look) phonesName() string {
	return l.t(i18n.ListPhonesFile, nil) + "-" + l.Now.Format(time.DateOnly) + ".pdf"
}

// Letterhead is the head and the foot of a printout.
func (l Look) Letterhead() pdf.Letterhead {
	r, g, b := settings.PrimaryRGB(l.ThemeCSS)
	return pdf.Letterhead{Accent: pdf.RGB{R: r, G: g, B: b}, Mark: settings.Initials(l.School), Logo: l.Logo,
		Footer: l.t(i18n.ExportPrinted, map[string]string{"date": l.day(), "time": l.Now.Format("15:04")}),
		PageOf: l.t(i18n.ExportPage, map[string]string{"n": "{n}", "m": "{m}"})}
}

// count says how many children a file holds, and of how many when the page was searched.
func (l Look) count(e Export) string {
	switch {
	case e.Children < e.Of:
		return l.t(i18n.ListSelection, map[string]string{"n": strconv.Itoa(e.Children), "of": strconv.Itoa(e.Of)})
	case e.Children == 1:
		return l.t(i18n.ListChildrenOne, nil)
	}
	return l.t(i18n.ListChildren, map[string]string{"n": strconv.Itoa(e.Children)})
}

// narrowed names the site and the level, as the line under the title; a school with one site or one level has no word for it.
func (l Look) narrowed(e Export) string {
	var out []string
	for _, x := range []struct {
		several bool
		name    string
		all     i18n.Key
	}{{e.bySite, e.Site, i18n.ListAllSites}, {e.byLevel, e.Level, i18n.ListAllLevels}} {
		if x.name == "" && x.several {
			x.name = l.t(x.all, nil)
		}
		if x.name != "" {
			out = append(out, x.name)
		}
	}
	return strings.Join(out, " · ")
}

// The columns of the telephone list, in points; the margins take the rest.
var phoneColumns = [...]float64{78, 97, 74, 74, 74, 118.28}

const (
	listSize = 8.0
	listLead = 9.6
	listPad  = 2.4
)

// danger is the colour of the note whom a child is not handed over to; the words say it too, for a black and white print.
var danger = pdf.RGB{R: .72, G: .11, B: .11}

// line is one row of a block: its cells by column (each its lines), or one text over the whole width.
type line struct {
	cells [len(phoneColumns)][]string
	text  []string
	bold  bool
	red   bool
}

func (n line) height() float64 {
	lines := max(1, len(n.text))
	for _, c := range n.cells {
		lines = max(lines, len(c))
	}
	return float64(lines)*listLead + listPad
}

const (
	listWidth = pdf.PageWidth - 2*pdf.Margin
	// wideText is the width of a text over the whole row: it is broken where it would be cut.
	wideText = listWidth - 4
)

func (l Look) numbers(p Person, kind string) string {
	var out []string
	for _, n := range p.Phones {
		if n.Kind == kind {
			out = append(out, FormatPhone(n.Number))
		}
	}
	return strings.Join(out, "\n")
}

// cells breaks the texts of a row into the lines of their columns.
func cells(bold bool, texts ...string) (out [len(phoneColumns)][]string) {
	for i, text := range texts {
		if text != "" {
			out[i] = pdf.Wrap(text, phoneColumns[i]-4, listSize, bold && i < 2, 0)
		}
	}
	return out
}

// block is what the list says about a child.
func (l Look) block(c Child) []line {
	var private []string
	for _, h := range c.Homes {
		for _, n := range h.Phones {
			private = append(private, FormatPhone(n))
		}
	}
	birth := ""
	if c.BirthDate != nil {
		birth = c.BirthDate.Format("02.01.2006")
	}
	head := line{bold: true, cells: cells(true, "", "", strings.Join(private, "\n"), "", FormatPhone(c.Mobile), strings.Join(c.Emails, "\n"))}
	head.cells[0] = pdf.Wrap(c.LastName+" "+c.FirstName, phoneColumns[0]+phoneColumns[1]-4, listSize+1, true, 0)
	out := []line{head}
	wide := func(text string, red bool) {
		if text != "" {
			out = append(out, line{text: pdf.Wrap(text, wideText, listSize, red, 0), red: red, bold: red})
		}
	}
	var facts []string
	for _, f := range []string{birth, c.ClassName} {
		if f != "" {
			facts = append(facts, f)
		}
	}
	for _, h := range c.Homes {
		address := h.Address.String()
		if h.Address.CountryCode == "CH" {
			address = strings.TrimSuffix(address, ", CH")
		}
		if address == "" {
			continue
		}
		if len(c.Homes) > 1 {
			address = l.t(i18n.ListHomeOf, map[string]string{"names": strings.Join(h.Guardians, ", ")}) + " " + address
		}
		facts = append(facts, address)
	}
	wide(strings.Join(facts, " · "), false)
	for _, name := range c.NotTo {
		wide("! "+l.t(i18n.ListNotTo, map[string]string{"name": name}), true)
	}
	if c.Own {
		wide(l.t(i18n.ListOwnChild, nil), false)
	}
	for _, p := range c.Persons {
		role := p.Role
		if p.NoCustody {
			role = strings.TrimSpace(role + "\n" + l.t(i18n.ListNoCustody, nil))
		}
		out = append(out, line{cells: cells(false, role, p.shown(c.LastName), l.numbers(p, people.PhonePrivate), l.numbers(p, people.PhoneWork),
			l.numbers(p, people.PhoneMobile), p.Email)})
	}
	return out
}

// shown is the name of a contact person next to a child: her last name only when it is another one than the child's.
func (p Person) shown(childLastName string) string {
	if strings.EqualFold(p.LastName, childLastName) {
		return p.FirstName
	}
	return p.Name()
}

// phones renders the telephone list: one block per child, never torn over two pages while it fits on one.
func (l Look) phones(list []Child, what Export) []byte {
	lh := l.Letterhead()
	var pages []*pdf.Page
	var page *pdf.Page
	y := 0.0
	bottom := pdf.Margin
	header := func() {
		page.Fill(pdf.RGB{R: .9, G: .9, B: .9}, pdf.Margin, y-listLead-2*listPad, listWidth, listLead+2*listPad)
		x := pdf.Margin
		for i, col := range []i18n.Key{i18n.ListColRole, i18n.ListColName, i18n.ListColPrivate, i18n.ListColWork, i18n.ListColMobile, i18n.ListColEmail} {
			page.TextIn(true, listSize, x+2, y-listLead, phoneColumns[i]-4, l.t(col, nil))
			x += phoneColumns[i]
		}
		y -= listLead + 2*listPad + 2
	}
	turn := func() {
		page = pdf.NewPage()
		pages = append(pages, page)
		y = pdf.PageHeight - pdf.Margin
		if len(pages) == 1 {
			line := slices.DeleteFunc([]string{l.School.Name, l.day(), l.narrowed(what), l.count(what), what.search.Line(l.Locale)}, func(s string) bool { return s == "" })
			y = page.Header(l.t(i18n.ListPhonesTitle, nil), strings.Join(line, " · "), lh)
		}
		header()
	}
	turn()
	full := pdf.PageHeight - 2*pdf.Margin - (listLead + 2*listPad + 2)
	for _, c := range list {
		block := l.block(c)
		height := 0.0
		for _, n := range block {
			height += n.height()
		}
		if y-height < bottom && (height <= full || y-block[0].height() < bottom) {
			turn()
		}
		for _, n := range block {
			if y-n.height() < bottom {
				turn()
			}
			l.draw(page, n, y)
			y -= n.height()
		}
		page.Line(pdf.Margin, y-1, pdf.Margin+listWidth, y-1, .4)
		y -= 4
	}
	for i, p := range pages {
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}

func (l Look) draw(page *pdf.Page, n line, y float64) {
	if n.red {
		// In the margin: the text of every line of a block begins below the name.
		page.Fill(danger, pdf.Margin-4, y-n.height()+1, 2, n.height()-2)
	}
	for i, t := range n.text {
		page.TextIn(n.bold, listSize, pdf.Margin+2, y-float64(i+1)*listLead+1, wideText, t)
	}
	x := pdf.Margin
	for i, c := range n.cells {
		size, width := listSize, phoneColumns[i]-4
		if n.bold && i == 0 {
			size, width = listSize+1, phoneColumns[0]+phoneColumns[1]-4
		}
		for j, t := range c {
			page.TextIn(n.bold && i == 0, size, x+2, y-float64(j+1)*listLead+1, width, t)
		}
		x += phoneColumns[i]
	}
}

// FormatPhone writes a Swiss number in E.164 as "+41 79 000 11 22"; any other number stays as it is stored.
func FormatPhone(n string) string {
	if len(n) != 12 || !strings.HasPrefix(n, "+41") {
		return n
	}
	return n[:3] + " " + n[3:5] + " " + n[5:8] + " " + n[8:10] + " " + n[10:]
}

// FileWord is a name for a file: letters, digits and hyphens.
func FileWord(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case strings.ContainsRune("äöüéèàç", r):
			b.WriteString(map[rune]string{'ä': "ae", 'ö': "oe", 'ü': "ue", 'é': "e", 'è': "e", 'à': "a", 'ç': "c"}[r])
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}
