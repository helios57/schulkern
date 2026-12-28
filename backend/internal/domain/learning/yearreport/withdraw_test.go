package yearreport_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/texts"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

func (s *site) correctWith(who, student string, withdraws bool) error {
	if err := s.correct(who, student); err != nil || !withdraws {
		return err
	}
	return s.choose(who, student, true)
}

func (s *site) choose(who, student string, withdraws bool) error {
	_, err := s.reports.SetYearReportWithdrawal(s.as(who), &learningv1.SetYearReportWithdrawalRequest{IdempotencyKey: key(), StudentId: student, AcademicYearId: s.year(), WithdrawsEarlier: withdraws})
	return err
}

// reaches checks every way of the family to the versions 1 to last: the list, the page, the file, and what stands beside another report.
func (s *site) reaches(what, who, student string, last int, open ...int) {
	s.t.Helper()
	var listed []int
	for _, r := range must(s.reports.ListMyYearReports(s.as(who), &learningv1.ListMyYearReportsRequest{}))(s.t).Reports {
		listed = append(listed, int(r.Version.Version))
	}
	slices.Sort(listed)
	if !slices.Equal(listed, open) {
		s.t.Errorf("%s: %s finds the versions %v, want %v", what, who, listed, open)
	}
	for n := 0; n <= last; n++ {
		code, why := codes.PermissionDenied, "year_report"
		if slices.Contains(open, n) || (n == 0 && len(open) > 0) {
			code, why = codes.OK, ""
		}
		page, err := s.readFinished(who, student, int32(n))
		want(s.t, err, code, why)
		_, err = s.file(who, student, int32(n))
		want(s.t, err, code, why)
		if page != nil && (len(page.Others) != len(open)-1 || page.Report.Version.WithdrawnAt != nil || page.Report.Version.WithdrawnByName != "") {
			s.t.Errorf("%s: version %d tells of others: %v", what, n, page)
		}
	}
}

// UJ-02.S129, E114: the table of the states of YEAR-REPORT §6, walked with one report. Before the finish every version stays with the family, whatever is
// chosen; a finish with the choice leaves the new version alone, one without it adds the new version; what is withdrawn never comes back.
//
// @UJ-02.E114
func TestWithdraw_everyState(t *testing.T) {
	s := newSite(t)
	s.template()
	s.writeAll(coach, s.julia)
	want(t, s.choose(coach, s.julia, true), codes.FailedPrecondition, "not_correcting")
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	const mother = "Katrin Widmer"
	yes, no := true, false
	open, last, corrected := []int{1}, 1, 0
	s.reaches("the first version", mother, s.julia, last+1, open...)
	for i, step := range []struct {
		begin bool
		then  []bool
		looks bool // the family opens every version while the correction is open
	}{
		{begin: no, looks: true},
		{begin: yes, looks: true},
		{begin: no},
		{begin: no, then: []bool{yes}, looks: true},
		{begin: yes, then: []bool{no}, looks: true},
		{begin: no},
		{begin: yes, then: []bool{no, yes, yes}},
		{begin: yes, looks: true},
		{begin: no, then: []bool{yes, no}, looks: true},
	} {
		what := fmt.Sprintf("correction %d", i+1)
		s.clock.Advance(time.Hour)
		want(t, s.correctWith(coach, s.julia, step.begin), codes.OK, "")
		chosen := step.begin
		for _, c := range step.then {
			want(t, s.choose(coach, s.julia, c), codes.OK, "")
			chosen = c
		}
		if r := s.mustReport(coach, s.julia); r.WithdrawsEarlier != chosen || r.FamilyReads == 0 {
			t.Errorf("%s: the page says %v", what, r.WithdrawsEarlier)
		}
		if p := s.preview(coach, s.julia); p.WithdrawsEarlier != chosen {
			t.Errorf("%s: the preview says %v", what, p.WithdrawsEarlier)
		}
		if step.looks {
			s.reaches(what+", open", mother, s.julia, last+1, open...)
		}
		want(t, s.finish(coach, s.julia, ""), codes.OK, "")
		last++
		if chosen {
			open = nil
		}
		open = append(open, last)
		corrected++
		s.reaches(what+", finished", mother, s.julia, last+1, open...)
		if r := s.mustReport(coach, s.julia); r.WithdrawsEarlier || len(r.Withdrawn) != last-len(open) {
			t.Errorf("%s: %d are withdrawn, want %d, the choice %v", what, len(r.Withdrawn), last-len(open), r.WithdrawsEarlier)
		}
	}
	if got := s.notices(mother); len(got) != corrected+1 || got[len(got)-1] != "corrected" {
		t.Errorf("her notices: %v", got)
	}
	if n := s.number(`SELECT count(*) FROM admin_audit_log WHERE action = 'YEAR_REPORT_WITHDRAWN'`); n != last-len(open) {
		t.Errorf("%d audit rows", n)
	}
	for _, sql := range []string{`UPDATE year_report_versions SET withdrawn_at = NULL, withdrawn_by = NULL WHERE version = 1`, `UPDATE year_report_versions SET withdrawn_at = now() WHERE version = 1`,
		`UPDATE year_report_versions SET withdrawn_by = (SELECT user_id FROM users WHERE first_name = 'Karin') WHERE version = 1`} {
		if _, err := s.pool.Exec(bg, sql); err == nil {
			t.Errorf("%s went through", sql)
		}
	}
	s.exec(`UPDATE year_report_versions SET withdrawn_by = NULL WHERE version = 1`) // the account goes
}

// Who chooses it, who reads what was withdrawn, and what its people learn.
func TestWithdraw_who(t *testing.T) {
	s := newSite(t)
	s.template()
	s.exec(`UPDATE student_guardians sg SET custody = false, academic_view = false, info_only = true, billing = false, pickup = false, consent_authority = false
		FROM guardians g JOIN users u USING (user_id) WHERE g.guardian_id = sg.guardian_id AND u.first_name = 'Peter' AND sg.student_id = $1::uuid`, s.levin)
	s.writeAll(coach, s.levin)
	want(t, s.finish(coach, s.levin, ""), codes.OK, "")
	v1 := must(s.file(admin, s.levin, 1))(t)
	want(t, s.correct(coach, s.levin), codes.OK, "")
	for _, who := range []string{"Lukas Meier", "Petra Lang", "Andrea Brunner", "Nicole Kaufmann"} {
		want(t, s.choose(who, s.levin, true), codes.PermissionDenied, "year_report")
	}
	p := s.preview(admin, s.levin)
	want(t, s.choose(admin, s.levin, true), codes.OK, "")
	// What the finisher read said nothing of it.
	_, err := s.reports.FinishYearReport(s.as(coach), &learningv1.FinishYearReportRequest{IdempotencyKey: key(), StudentId: s.levin, AcademicYearId: s.year(), ContentSha256: p.ContentSha256})
	want(t, err, codes.Aborted, "stale")
	before := s.number(`SELECT count(*) FROM domain_events e WHERE $1 = ANY(e.scopes)`, "user:"+s.user("Peter Kaufmann"))
	want(t, s.finish(coach, s.levin, ""), codes.OK, "")
	if n := s.number(`SELECT count(*) FROM domain_events e WHERE $1 = ANY(e.scopes)`, "user:"+s.user("Peter Kaufmann")); n != before+1 {
		t.Errorf("the page of the father for information only hears %d events", n-before)
	}
	for _, who := range []string{"Nicole Kaufmann", "Peter Kaufmann"} {
		s.reaches("withdrawn", who, s.levin, 3, 2)
	}
	equal(t, "her notices", s.notices("Nicole Kaufmann"), "ready", "corrected")
	equal(t, "his notices", s.notices("Peter Kaufmann"))

	r := s.mustReport(admin, s.levin)
	if len(r.Withdrawn) != 1 || r.Withdrawn[0].Version != 1 || r.Withdrawn[0].WithdrawnByName != coach || r.Withdrawn[0].WithdrawnAt == nil || !r.Withdrawn[0].Opens {
		t.Errorf("the leadership: %v", r.Withdrawn)
	}
	if got := must(s.file(admin, s.levin, 1))(t); string(got) != string(v1) {
		t.Error("the withdrawn version changed")
	}
	if r = s.mustReport(coach, s.levin); len(r.Withdrawn) != 1 || r.Withdrawn[0].Opens {
		t.Errorf("the coach: %v", r.Withdrawn)
	}
	for _, who := range []string{coach, "Lukas Meier", "Andrea Brunner"} {
		_, err := s.file(who, s.levin, 1)
		want(t, err, codes.PermissionDenied, "year_report")
	}
	if r = s.mustReport("Lukas Meier", s.levin); r.Withdrawn != nil {
		t.Errorf("a teacher learns of it: %v", r.Withdrawn)
	}
}

// With a day ahead the family reads nothing from the finish until that day, and a version it never could read is no case for a withdrawal.
func TestWithdraw_aDayAhead(t *testing.T) {
	s := newSite(t)
	s.template()
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-06-30'`)
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	want(t, s.correctWith(coach, s.julia, true), codes.FailedPrecondition, "nothing_to_withdraw")
	s.clock.Set(at(2027, time.July, 1))
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	s.reaches("her first", "Katrin Widmer", s.julia, 2, 1)
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-07-09'`)
	want(t, s.correctWith(coach, s.julia, true), codes.OK, "")
	s.reaches("while it is corrected", "Katrin Widmer", s.julia, 2, 1)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	s.reaches("until the day", "Katrin Widmer", s.julia, 3)
	s.clock.Set(at(2027, time.July, 9))
	s.runVisible()
	s.reaches("from the day on", "Katrin Widmer", s.julia, 3, 2)
	equal(t, "her notices", s.notices("Katrin Widmer"), "ready", "corrected")
}

// UJ-02.S127, S128, E113: the report encloses the table or the whole evaluation, with the explanation of the school in its box, and keeps what it was
// finished with. A template that was there before encloses the table alone.
//
// @UJ-02.E113
func TestEnclosure(t *testing.T) {
	s := newSite(t)
	l, id := s.bySubject()
	l.table = overviewTable("Das Schuljahr an der Spiel-Schule hat Epochen von sieben bis acht Wochen.")
	enclose := func(overview, year bool) {
		t.Helper()
		must(s.templates.SaveYearReportTemplate(s.as(admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion,
			EnclosesOverview: &overview, EnclosesYear: &year}))(t)
	}
	if tpl := s.get(id); !tpl.EnclosesOverview || tpl.EnclosesYear {
		t.Errorf("a template as it was: %v %v", tpl.EnclosesOverview, tpl.EnclosesYear)
	}
	last := func(doc []byte) string { p := pagesOf(doc); return p[len(p)-1] }
	page := last(s.preview(coach, s.julia).Pdf)
	for _, x := range []string{"Modulübersicht 2026/27", "Erklärungen", "sieben bis acht Wochen", "nicht abgeschl."} {
		if !strings.Contains(page, x) {
			t.Errorf("the table alone has no %q: %s", x, page)
		}
	}
	if strings.Contains(page, "Eingeschrieben") {
		t.Errorf("the table alone has the figures: %s", page)
	}
	want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")

	enclose(true, true)
	l.table.Explanation = overviewTable("Neu sind es sechs bis sieben Wochen.").Explanation
	page = last(s.preview(coach, s.levin).Pdf)
	for _, x := range []string{"Jahresauswertung 2026/27", "Eingeschrieben", "24 WS", "15.08.2026", "Mathematik", "Alle Module im Schuljahr", "sechs bis sieben Wochen", "Algebra"} {
		if !strings.Contains(page, x) {
			t.Errorf("the whole evaluation has no %q: %s", x, page)
		}
	}
	want(t, s.finish(coach, s.levin, "Fertig."), codes.OK, "")
	enclose(false, true) // without the table there is no whole one either
	if tpl := s.get(id); tpl.EnclosesOverview || tpl.EnclosesYear {
		t.Errorf("nothing enclosed: %v %v", tpl.EnclosesOverview, tpl.EnclosesYear)
	}

	// What is finished keeps its box, its enclosure and its table; the family reads the same.
	mine := must(s.readFinished("Katrin Widmer", s.julia, 0))(t).Overview
	if mine.Evaluation != nil || !strings.Contains(mine.Explanation.String(), "sieben bis acht") {
		t.Errorf("Julia: %v", mine)
	}
	his := must(s.readFinished("Nicole Kaufmann", s.levin, 0))(t).Overview
	if len(his.Evaluation.GetFigures()) != 1 || his.Evaluation.Epochs[0].Length != 1000 || his.Evaluation.Subjects[0].Light != 0xFF8000 || !strings.Contains(his.Explanation.String(), "sechs bis sieben") {
		t.Errorf("Levin: %v", his)
	}
	if text := textOf(must(s.file("Katrin Widmer", s.julia, 0))(t)); !strings.Contains(text, "sieben bis acht Wochen") {
		t.Errorf("her PDF: %s", text)
	}
	if n := s.number(`SELECT count(*) FROM admin_audit_log WHERE field LIKE 'year_report:enclosure:%' AND (before_value, after_value) IN (('true', 'year'), ('year', 'false'))`); n != 2 {
		t.Errorf("%d audit rows", n)
	}
	// A copy for the next year encloses the same.
	enclose(true, true)
	copied := must(s.templates.CreateYearReportTemplate(s.as(admin), &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: key(), LevelId: s.text(`SELECT level_id::text FROM school_levels WHERE name = 'Oberstufe'`), CopyFrom: id}))(t)
	if !s.get(copied.TemplateId).EnclosesYear {
		t.Error("a copy lost the whole evaluation")
	}
}

// The title of the lists and the hint below it never stand alone at the end of a page: they go to the next one with the box, wherever the first part ends.
// A box too high for a page begins right below them.
func TestEnclosure_titleWithItsBox(t *testing.T) {
	s := newSite(t)
	l, id := s.bySubject()
	yes := true
	must(s.templates.SaveYearReportTemplate(s.as(admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion,
		EnclosesOverview: &yes, EnclosesYear: &yes}))(t)
	// The short box stands there whole, the long one with its beginning.
	for name, sentences := range map[string]struct{ all, least int }{"short": {5, 5}, "long": {90, 2}} {
		var moved []bool
		for bars := 1; bars <= 34; bars++ {
			l.table = overviewTable(strings.Repeat("Ein Satz zu den Epochen.\n\n", sentences.all))
			e := l.table.Evaluation
			for len(e.Subjects) < bars {
				e.Subjects, e.Colours = append(e.Subjects, e.Subjects[0]), append(e.Colours, e.Colours[0])
			}
			pages := pagesOf(s.preview(coach, s.julia).Pdf)
			at := slices.IndexFunc(pages, func(p string) bool { return strings.Contains(p, "Alle Module im Schuljahr") })
			if at < 0 || !strings.Contains(pages[at], "Erklärungen") || strings.Count(pages[at], "Ein Satz zu den Epochen.") < sentences.least {
				t.Errorf("%s, %d subjects: the title stands without its box", name, bars)
				continue
			}
			moved = append(moved, !strings.Contains(pages[at], "4 von 5"))
		}
		if !slices.Contains(moved, true) || !slices.Contains(moved, false) {
			t.Errorf("%s: the cases do not cross the end of a page: %v", name, moved)
		}
	}
}

// overviewTable is what epochs gives for one epoch with two modules and the text of the school.
func overviewTable(explanation string) *people.YearOverview {
	return &people.YearOverview{Columns: []string{"Modul", "Fach", "abgeschl.", "Upgrade", "besucht", "nicht abgeschl."}, Total: "Ganzes Jahr: 80 %", Explanation: texts.Format("Erklärungen", explanation, nil),
		Epochs: []people.OverviewEpoch{{Name: "Epoche 1", Share: "80 % der WS abgeschlossen", Sums: [4]string{"4,0", "0,0", "0,0", "1,0"},
			Rows: []people.OverviewRow{{Module: "Algebra", Subject: "Mathematik", Cells: [4]string{"4,0"}}, {Module: "Solar", Cells: [4]string{3: "1,0"}}}}},
		Evaluation: &people.YearEvaluation{Title: "Jahresauswertung 2026/27", Figures: []pdf.Figure{{Label: "Eingeschrieben", Value: "24 WS", Text: "12 Module"}}, EpochsTitle: "Epochen",
			Epochs: []pdf.Span{{Name: "Epoche 1", Days: "15.08.2026–09.10.2026", First: "19 von 24 WS", Second: "10 von 12 Modulen", Length: 1, Done: 0.8}}, SubjectsTitle: "Wochenstunden nach Fach",
			Subjects: []pdf.Bar{{Name: "Mathematik", Value: "4 von 5", Track: 1, Fill: 0.8, Light: pdf.RGB{R: 1, G: 0.5}, Strong: pdf.RGB{R: 0.6}}}, Colours: []int32{1}, ModulesTitle: "Alle Module im Schuljahr"}}
}
