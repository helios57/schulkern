package yearreport

import (
	"context"
	"math"
	"strconv"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/people"
	shared "github.com/helios57/schulkern/backend/internal/core/texts"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The enclosure (YEAR-REPORT §3a; REQ-CUST-ACAD-078; UJ-02.S98, S128): the table of the yearly evaluation, or the whole of it, which epochs computes
// and gives ready to be drawn. A finished version keeps its own copy.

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
	o, err := texts.Overview(ctx, db, now, v.template.language, v.child.id, v.year.id, v.template.whole)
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
	out.Explanation = o.Explanation
	if e := o.Evaluation; e != nil {
		x := &learningv1.YearReportEvaluation{Title: e.Title, EpochsTitle: e.EpochsTitle, SubjectsTitle: e.SubjectsTitle, ModulesTitle: e.ModulesTitle}
		for _, f := range e.Figures {
			x.Figures = append(x.Figures, &learningv1.YearReportFigure{Label: f.Label, Value: f.Value, Text: f.Text})
		}
		for _, y := range e.Epochs {
			x.Epochs = append(x.Epochs, &learningv1.YearReportEpochLine{Name: y.Name, Days: y.Days, First: y.First, Second: y.Second, Length: thousandths(y.Length), Done: thousandths(y.Done)})
		}
		for i, b := range e.Subjects {
			x.Subjects = append(x.Subjects, &learningv1.YearReportBar{Name: b.Name, Value: b.Value, Track: thousandths(b.Track), Fill: thousandths(b.Fill), Light: packed(b.Light),
				Strong: packed(b.Strong), Colour: e.Colours[i]})
		}
		out.Evaluation = x
	}
	return out
}

func thousandths(f float64) int32 { return int32(math.Round(f * 1000)) }

// packed is a colour as 0xRRGGBB, colour reads it back.
func packed(c pdf.RGB) uint32 {
	b := func(f float64) uint32 { return uint32(math.Round(f * 255)) }
	return b(c.R)<<16 | b(c.G)<<8 | b(c.B)
}

func colour(v uint32) pdf.RGB {
	return pdf.RGB{R: float64(v>>16&255) / 255, G: float64(v>>8&255) / 255, B: float64(v&255) / 255}
}

// enclosure is what goes with the reports of a template, as the audit trail names it.
func (t *template) enclosure() string {
	if t.encloses && t.whole {
		return "year"
	}
	return strconv.FormatBool(t.encloses)
}

// evaluation draws the first part of the yearly evaluation.
func (s *sheet) evaluation(e *learningv1.YearReportEvaluation) {
	const gap = 12.0
	accent, figures := colour(s.content.GetAccent()), make([]pdf.Figure, len(e.GetFigures()))
	for i, f := range e.GetFigures() {
		figures[i] = pdf.Figure{Label: f.GetLabel(), Value: f.GetValue(), Text: f.GetText()}
	}
	title := func(text string, with float64) {
		s.y -= 8
		s.room(bodyLead + with)
		s.page().Text(true, subheadSize, pdf.Margin, s.y, text)
		s.y -= 8
	}
	if len(figures) > 0 {
		height := pdf.FiguresHeight(figures, textWidth)
		s.room(height + gap)
		s.page().Figures(accent, pdf.Margin, s.y+4, textWidth, figures)
		s.y -= height + gap
	}
	title(e.GetEpochsTitle(), 2*pdf.SpanHeight)
	for i, x := range e.GetEpochs() {
		s.room(pdf.SpanHeight)
		s.y -= pdf.SpanHeight
		s.page().Span(accent, pdf.Margin, s.y, textWidth, pdf.Span{Name: x.GetName(), Days: x.GetDays(), First: x.GetFirst(), Second: x.GetSecond(),
			Length: float64(x.GetLength()) / 1000, Done: float64(x.GetDone()) / 1000}, i%2 == 0)
	}
	s.y -= gap
	if len(e.GetSubjects()) == 0 {
		return
	}
	title(e.GetSubjectsTitle(), 2*pdf.BarHeight)
	for _, b := range e.GetSubjects() {
		s.room(pdf.BarHeight)
		s.y -= pdf.BarHeight
		s.page().Bar(pdf.Margin, s.y, textWidth, pdf.Bar{Name: b.GetName(), Value: b.GetValue(), Track: float64(b.GetTrack()) / 1000, Fill: float64(b.GetFill()) / 1000,
			Light: colour(b.GetLight()), Strong: colour(b.GetStrong())})
	}
	s.y -= gap
}

// overview draws the enclosure on a page of its own, with the rows of the yearly evaluation (pdf.StatusRow).
func (s *sheet) overview(o *learningv1.YearReportOverview) {
	const noteSize, noteLead = 9.0, 13.0
	if o == nil {
		return
	}
	s.begin()
	box := shared.Box(o.GetExplanation())
	lines := func(text string, size float64, bold bool) float64 {
		return float64(len(pdf.Wrap(text, textWidth, size, bold, 0)))
	}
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
	if e := o.GetEvaluation(); e != nil {
		line(true, headSize, 18, e.GetTitle())
		s.evaluation(e)
		s.y -= 8
		// The title and the hint go along with the box, and with the beginning of the first epoch.
		above := bodyLead*lines(e.GetModulesTitle(), subheadSize, true) + noteLead*lines(o.GetNote(), noteSize, false)
		s.room(box.Room(textWidth, above, 6*row.Lead, pdf.PageHeight-pdf.Margin-9-28-foot))
		line(true, subheadSize, bodyLead, e.GetModulesTitle())
	} else {
		line(true, headSize, 18, o.GetTitle())
	}
	line(false, noteSize, noteLead, o.GetNote())
	if box != nil {
		s.y = box.Draw(s.page(), pdf.Margin, s.y+4, textWidth, foot, func() (*pdf.Page, float64) { s.begin(); return s.page(), s.y }) - 8
	}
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
