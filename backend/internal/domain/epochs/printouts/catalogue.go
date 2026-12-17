package printouts

import (
	"sort"
	"strconv"
	"strings"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// Texts are the module texts the offering list does not carry.
type Texts struct {
	Description string
	Goals       []string
}

// The type sizes of the catalogue.
const (
	catSize = 8.0
	catLead = 10.0
)

// flow is a cursor that writes lines down the pages and starts a new page, with the title of the printout, when one is full.
type flow struct {
	c       Context
	heading string
	pages   []*pdf.Page
	p       *pdf.Page
	y       float64
}

// need makes room for n lines.
func (f *flow) need(n float64) {
	if f.p != nil && f.y-n >= 50 {
		return
	}
	f.p = pdf.NewPage()
	f.pages = append(f.pages, f.p)
	f.y = pdf.PageHeight - pdf.Margin
	f.p.Text(true, 10, pdf.Margin, f.y-10, f.heading)
	f.y -= 22
}

func (f *flow) line(bold bool, size float64, x float64, s string) {
	f.need(catLead)
	f.p.TextIn(bold, size, x, f.y-size, pdf.PageWidth-pdf.Margin-x, s)
	f.y -= catLead
}

// Catalogue is the module catalogue of an epoch for one reader: the released offerings she sees, grouped by subject and sorted by
// title, each with Art, WS, weekday and window or own time or no fixed time, room, teachers, description, learning goals and the
// places that are free (the limit less the confirmed and the requested places).
func Catalogue(c Context, e catalog.Epoch, list []*epochsv1.Offering, texts map[string]Texts) ([]byte, error) {
	lh := c.letterhead([]pdf.Fact{{
		Label: c.t(i18n.ExportFactEpoch, nil),
		Value: c.t(i18n.PrintCatalogueEpoch, map[string]string{"n": strconv.Itoa(e.Number), "first": e.First.Format("02.01."), "last": Day(e.Last)}),
	}})
	title := c.t(i18n.PrintCatalogueTitle, nil)
	f := &flow{c: c, heading: title}
	first := pdf.NewPage()
	f.pages = append(f.pages, first)
	f.p = first
	f.y = first.Header(title, c.School.Name, lh)

	sorted := append([]*epochsv1.Offering(nil), list...)
	none := c.t(i18n.PrintNoSubject, nil)
	subject := func(o *epochsv1.Offering) string {
		if o.GetSubjectName() == "" {
			return none
		}
		return o.GetSubjectName()
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if sa, sb := subject(a), subject(b); sa != sb {
			if (sa == none) != (sb == none) {
				return sb == none
			}
			return sortKey(sa) < sortKey(sb)
		}
		if ta, tb := sortKey(a.GetModuleTitle()), sortKey(b.GetModuleTitle()); ta != tb {
			return ta < tb
		}
		return a.GetFields().GetGroupLabel() < b.GetFields().GetGroupLabel()
	})
	current := "\x00"
	for _, o := range sorted {
		if s := subject(o); s != current {
			current = s
			f.need(3 * catLead)
			f.y -= 2
			if tint, ok := Tint(o.GetSubjectColour()); ok {
				f.p.Fill(tint, pdf.Margin, f.y-12, pdf.PageWidth-2*pdf.Margin, 14)
			}
			f.line(true, 10, pdf.Margin+3, s)
			f.y -= 2
		}
		f.need(4 * catLead)
		head := titleOf(o)
		if limit := o.GetFields().GetMaxParticipants(); limit > 0 {
			head = c.t(i18n.PrintFree, map[string]string{"title": head, "free": strconv.Itoa(int(max(0, limit-o.GetEnrolled()-o.GetRequested()))), "max": strconv.Itoa(int(limit))})
		}
		f.line(true, 9, pdf.Margin, head)
		parts := []string{c.artOf(o)}
		if ws := o.GetWorkloadTenths(); ws > 0 {
			parts = append(parts, c.t(i18n.PrintWS, map[string]string{"n": c.tenths(ws)}))
		}
		fl := o.GetFields()
		switch {
		case fl.GetWeekday() == 0:
			parts = append(parts, c.t(i18n.ExportNoTime, nil))
		case fl.GetOwnStart() != "":
			parts = append(parts, c.weekday(int(fl.GetWeekday()))+" "+o.GetStartsAt()+"–"+o.GetEndsAt()+" · "+c.t(i18n.PrintOwnTime, nil))
		default:
			parts = append(parts, c.weekday(int(fl.GetWeekday()))+" "+o.GetStartsAt()+"–"+o.GetEndsAt())
		}
		if o.GetRoomName() != "" {
			parts = append(parts, o.GetRoomName())
		}
		if len(o.GetTeacherNames()) > 0 {
			parts = append(parts, strings.Join(o.GetTeacherNames(), ", "))
		}
		for _, l := range pdf.Wrap(strings.Join(parts, " · "), pdf.PageWidth-2*pdf.Margin-8, catSize, false, 0) {
			f.line(false, catSize, pdf.Margin+8, l)
		}
		t := texts[o.GetModuleId()]
		if t.Description != "" {
			for _, l := range pdf.Wrap(t.Description, pdf.PageWidth-2*pdf.Margin-8, catSize, false, 0) {
				f.line(false, catSize, pdf.Margin+8, l)
			}
		}
		if len(t.Goals) > 0 {
			for _, l := range pdf.Wrap(c.t(i18n.PrintGoals, nil)+": "+strings.Join(t.Goals, "; "), pdf.PageWidth-2*pdf.Margin-8, catSize, false, 0) {
				f.line(false, catSize, pdf.Margin+8, l)
			}
		}
		f.y -= 5
	}
	return compose(f.pages, lh), nil
}

// folding sorts the umlauts and accents of the school's languages with their base letter.
var folding = strings.NewReplacer("ä", "a", "à", "a", "â", "a", "é", "e", "è", "e", "ê", "e", "ë", "e", "î", "i", "ï", "i", "ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c")

// sortKey is the key a title sorts by: lower case, accents folded.
func sortKey(s string) string { return folding.Replace(strings.ToLower(s)) }
