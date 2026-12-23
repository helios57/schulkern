package yearreport

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/people"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The enclosure *Modulübersicht* (YEAR-REPORT §3a; slice 6B.6; REQ-CUST-ACAD-078; UJ-02.S98): the table of the yearly evaluation, which epochs computes
// and gives as finished rows. A finished version keeps its own copy.

var (
	wordOverview     = texts{"Modulübersicht {year}", "Aperçu des modules {year}", "Panoramica dei moduli {year}", "Module overview {year}"}
	wordOverviewNote = texts{
		"Zahlen in Wochenstunden (WS). Module, die nicht zählen, sind nicht aufgeführt.",
		"Chiffres en heures hebdomadaires (HH). Les modules qui ne comptent pas ne figurent pas dans la liste.",
		"Cifre in ore settimanali (OS). I moduli che non contano non sono elencati.",
		"Figures in weekly hours (WH). Modules that do not count are not listed.",
	}
)

// enclose reads the table for a report that is being written, when its template encloses it: for the page and for the finish, not for every saved
// field. There is none while epochs is off and on a level without completion sheets.
func (s base) enclose(ctx context.Context, db Querier, now time.Time, v *view) error {
	texts := s.People.OfferingTexts()
	if !v.template.encloses || texts == nil || v.final || v.child.report.correcting() {
		return nil
	}
	o, err := texts.Overview(ctx, db, now, v.template.language, v.child.id, v.year.id)
	if err != nil || o == nil {
		return err
	}
	v.overview = overviewProto(o, v.template.language, v.year.name)
	return nil
}

func overviewProto(o *people.YearOverview, lang i18n.Locale, year string) *learningv1.YearReportOverview {
	out := &learningv1.YearReportOverview{Title: put(wordOverview.in(lang), "{year}", year), Note: wordOverviewNote.in(lang), Columns: o.Columns, Total: o.Total}
	for _, e := range o.Epochs {
		x := &learningv1.YearReportOverviewEpoch{Name: e.Name, Sums: e.Sums[:], Share: e.Share}
		for _, r := range e.Rows {
			x.Rows = append(x.Rows, &learningv1.YearReportOverviewRow{Module: r.Module, Subject: r.Subject, Cells: r.Cells[:]})
		}
		out.Epochs = append(out.Epochs, x)
	}
	return out
}

// overview draws the enclosure on a page of its own, with the rows of the yearly evaluation (pdf.StatusRow).
func (s *sheet) overview(o *learningv1.YearReportOverview) {
	if o == nil {
		return
	}
	s.begin()
	line := func(bold bool, size, lead float64, text string) {
		for _, l := range pdf.Wrap(text, textWidth, size, bold, 0) {
			s.room(lead)
			s.page().Text(bold, size, pdf.Margin, s.y, l)
			s.y -= lead
		}
	}
	row := pdf.StatusRow{X: pdf.Margin, Width: textWidth, Cell: 66, Size: 9, Lead: 11.5}
	draw := func(title string, cells []string, bold bool) {
		var four [4]string
		copy(four[:], cells)
		s.room(row.Height(title, bold))
		s.y -= row.Draw(s.page(), s.y+row.Size, title, four, bold)
	}
	line(true, headSize, 18, o.GetTitle())
	line(false, 9, 13, o.GetNote())
	var head, cells = "", []string(nil)
	if c := o.GetColumns(); len(c) == 6 {
		head, cells = c[0]+" · "+c[1], c[2:]
	}
	for _, e := range o.GetEpochs() {
		s.y -= 8
		s.room(5 * row.Lead)
		line(true, subheadSize, bodyLead, e.GetName())
		draw(head, cells, true)
		for _, r := range e.GetRows() {
			draw(rowTitle(r), r.GetCells(), false)
		}
		draw("", e.GetSums(), true)
		s.y -= 2
		line(false, 9, 13, e.GetShare())
	}
	s.y -= 8
	line(true, subheadSize, bodyLead, o.GetTotal())
}

func rowTitle(r *learningv1.YearReportOverviewRow) string {
	if r.GetSubject() == "" {
		return r.GetModule()
	}
	return r.GetModule() + " · " + r.GetSubject()
}
