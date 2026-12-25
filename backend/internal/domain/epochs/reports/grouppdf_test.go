package reports_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/reports"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func (s *site) overviewPDF(ctx context.Context, req *epochsv1.GetCoachOverviewPdfRequest) (*epochsv1.ExportFile, error) {
	r, err := s.svc.GetCoachOverviewPdf(ctx, req)
	return r.GetFile(), err
}

func (s *site) reportsPDF(ctx context.Context, req *epochsv1.GetCoachReportsPdfRequest) (*epochsv1.ExportFile, error) {
	r, err := s.svc.GetCoachReportsPdf(ctx, req)
	return r.GetFile(), err
}

// UJ-16.S17, S18: the overview holds the figures of the list on one page; the combined file holds the reports of the coachees, each beginning
// on its own page and equal to the student's own.
func TestCoachPDFs(t *testing.T) {
	s := newSite(t)
	nora, _, _, _ := s.lukasGroup()
	lukas := s.as(s.user("Lukas Meier"))
	list := s.coachStats(lukas, &epochsv1.GetCoachStatisticsRequest{}).Statistics
	f, err := s.overviewPDF(lukas, &epochsv1.GetCoachOverviewPdfRequest{})
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "group-epoch.pdf", f.Data)
	if f.FileName != "gruppenuebersicht-epoche-2.pdf" || pagesOf(f.Data) != 1 || int(f.Rows) != len(list.Rows)+len(list.Feedback) {
		t.Errorf("%s, %d pages, %d rows", f.FileName, pagesOf(f.Data), f.Rows)
	}
	lines := linesOf(f.Data)
	has(t, lines, "Gruppenübersicht Epoche 2", "Lukas Meier", "10 Coachees", "Norah Keller", "20,5", "19", "unter dem Ziel", "Mit Rückmeldung (keine Abschlüsse, kein Ziel)")
	for _, r := range list.Rows {
		has(t, lines, r.Name)
	}

	// UJ-17.S172 (Go): a search leaves whom it found, and the sums are theirs; the same for the statistics of the school per student, not per subject.
	keller := &commonv1.ListSearch{Text: "norah", Ids: []string{nora, newKey()}}
	f, err = s.overviewPDF(lukas, &epochsv1.GetCoachOverviewPdfRequest{Search: keller})
	if err != nil || f.Rows != 1 {
		t.Fatalf("a search: %v, %v", f.GetRows(), err)
	}
	lines = linesOf(f.Data)
	has(t, lines, "1 Coachee", "Norah Keller")
	if text := strings.Join(lines, " "); !strings.Contains(text, "Suche: «norah»") || strings.Contains(text, "Mael Wyss") {
		t.Errorf("a search: %s", text)
	}
	if f, err := s.reportsPDF(lukas, &epochsv1.GetCoachReportsPdfRequest{Search: keller}); err != nil || f.Rows != 1 {
		t.Errorf("the reports of a search: %v, %v", f.GetRows(), err)
	}
	if _, err := s.reportsPDF(lukas, &epochsv1.GetCoachReportsPdfRequest{Search: &commonv1.ListSearch{Text: "x"}}); says(err) != "FailedPrecondition empty" {
		t.Errorf("nobody found: %v", err)
	}
	if _, err := s.svc.GetSchoolStatisticsPdf(lukas, &epochsv1.GetSchoolStatisticsPdfRequest{Search: &commonv1.ListSearch{Text: "x"}}); says(err) != "FailedPrecondition empty" {
		t.Errorf("nobody of the school found: %v", err)
	}
	// The trail says that a file of the school admin is one of a searched page, never the word.
	admin := s.staff(authz.RoleSchoolAdmin)
	if _, err := s.overviewPDF(admin, &epochsv1.GetCoachOverviewPdfRequest{CoachUserId: s.user("Lukas Meier"), Search: keller}); err != nil {
		t.Error(err)
	}
	if _, err := s.svc.GetSchoolStatisticsPdf(admin, &epochsv1.GetSchoolStatisticsPdfRequest{Search: keller}); err != nil {
		t.Error(err)
	}
	if n := s.n(`SELECT count(*) FROM admin_audit_log WHERE after_value IN ('group-epoch=2=searched', 'school-epoch=2=searched')`); n != 2 {
		t.Errorf("%d rows say that the page was searched", n)
	}
	long := &commonv1.ListSearch{Text: strings.Repeat("a", 101)}
	if _, err := s.overviewPDF(lukas, &epochsv1.GetCoachOverviewPdfRequest{Search: long}); says(err) != "InvalidArgument search" {
		t.Errorf("a long search: %v", err)
	}
	if _, err := s.svc.GetSchoolStatisticsPdf(lukas, &epochsv1.GetSchoolStatisticsPdfRequest{Search: long}); says(err) != "InvalidArgument search" {
		t.Errorf("a long search of the school: %v", err)
	}
	for _, bySubject := range []bool{false, true} {
		got, err := s.svc.GetSchoolStatisticsPdf(lukas, &epochsv1.GetSchoolStatisticsPdfRequest{Search: keller, BySubject: bySubject})
		if err != nil {
			t.Fatal(err)
		}
		if named := strings.Contains(strings.Join(linesOf(got.File.Data), " "), "Suche: «norah»"); named == bySubject || !bySubject && got.File.Rows != 1 {
			t.Errorf("by subject %t: the search is named: %t, %d rows", bySubject, named, got.File.Rows)
		}
	}

	f, err = s.reportsPDF(lukas, &epochsv1.GetCoachReportsPdfRequest{})
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "group-reports.pdf", f.Data)
	all := linesOf(f.Data)
	if titles := count(all, "Epochenauswertung Epoche 2"); titles != len(list.Rows) || int(f.Rows) != titles || f.FileName != "auswertungen-epoche-2.pdf" {
		t.Errorf("%d reports for %d coachees, %s", titles, len(list.Rows), f.FileName)
	}
	one, err := s.epochPDF(lukas, nora, 2)
	if err != nil {
		t.Fatal(err)
	}
	own := linesOf(one.Data)
	// Her report starts with the school's logo letter and the title, and ends with its page number.
	at := slices.Index(all, "Norah Keller") - slices.Index(own, "Norah Keller")
	if at < 0 || !slices.Equal(all[at:at+len(own)], own) {
		t.Errorf("her report in the file is not her own:\n%q\n%q", all[max(0, at):min(len(all), max(0, at)+len(own))], own)
	}

	// The school year.
	f, err = s.overviewPDF(lukas, &epochsv1.GetCoachOverviewPdfRequest{WholeYear: true})
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "group-year.pdf", f.Data)
	has(t, linesOf(f.Data), "Gruppenübersicht Schuljahr 2026/27", "Vorläufig · Stand 19.12.2026")
	if f, err = s.reportsPDF(lukas, &epochsv1.GetCoachReportsPdfRequest{WholeYear: true}); err != nil || f.FileName != "auswertungen-2026-27.pdf" ||
		count(linesOf(f.Data), "Jahresauswertung 2026/27") != len(list.Rows) {
		t.Errorf("the year: %s, %v", f.GetFileName(), err)
	}
}

func count(lines []string, line string) (n int) {
	for _, l := range lines {
		if l == line {
			n++
		}
	}
	return n
}

// UJ-16.S18, S20: only the coach, her deputy and the school admin; each download of the school admin writes an audit row on the coach. A planned
// epoch and a coach without coachees have no file.
func TestCoachPDFs_whoMay(t *testing.T) {
	s := newSite(t)
	s.lukasGroup()
	lukas := s.user("Lukas Meier")
	idle := s.user("Simon Hunziker")
	s.exec(`UPDATE student_enrollments se SET coach_user_id = $2::uuid FROM classes c WHERE c.class_id = se.class_id AND coalesce(se.coach_user_id, c.class_teacher_user_id) = $1::uuid`,
		idle, s.user("Petra Lang"))
	rows := func() int { return s.n(`SELECT count(*) FROM admin_audit_log WHERE action = 'REPORT_EXPORTED'`) }
	both := func(ctx context.Context, coach, epoch string) []string {
		_, a := s.overviewPDF(ctx, &epochsv1.GetCoachOverviewPdfRequest{CoachUserId: coach, EpochId: epoch})
		_, b := s.reportsPDF(ctx, &epochsv1.GetCoachReportsPdfRequest{CoachUserId: coach, EpochId: epoch})
		return []string{says(a), says(b)}
	}
	for who, x := range map[string]struct {
		ctx                context.Context
		coach, epoch, want string
	}{
		"another teacher": {s.as(s.user("Simon Hunziker")), lukas, "", "PermissionDenied coach"},
		"the secretary":   {s.staff(authz.RoleSecretary), lukas, "", "PermissionDenied permission denied"},
		"a planned epoch": {s.as(lukas), "", s.epoch(4), "FailedPrecondition not_started"},
		"no coachees":     {s.as(idle), "", "", "FailedPrecondition empty"},
		"no such epoch":   {s.as(lukas), "", "x", "InvalidArgument epoch_id"},
		"the coach":       {s.as(lukas), lukas, "", ""},
	} {
		for _, got := range both(x.ctx, x.coach, x.epoch) {
			if !strings.HasPrefix(got, x.want) || (x.want == "") != (got == "") {
				t.Errorf("%s: %q, want %q", who, got, x.want)
			}
		}
	}
	if n := rows(); n != 0 {
		t.Errorf("%d audit rows before the school admin", n)
	}
	if got := both(s.staff(authz.RoleSchoolAdmin), lukas, ""); got[0] != "" || got[1] != "" || rows() != 2 {
		t.Errorf("the school admin: %q, %d rows", got, rows())
	}
	if n := s.n(`SELECT count(*) FROM admin_audit_log WHERE action = 'REPORT_EXPORTED' AND subject_kind = 'STAFF' AND subject_id = $1::uuid AND after_value = 'group-epoch=2'`, lukas); n != 2 {
		t.Errorf("%d rows on the coach", n)
	}
}

// A file that does not fit into one answer is refused.
func TestCoachPDFs_large(t *testing.T) {
	s := newSite(t)
	s.lukasGroup()
	t.Cleanup(reports.SetMaxPDF(1 << 10))
	if _, err := s.reportsPDF(s.as(s.user("Lukas Meier")), &epochsv1.GetCoachReportsPdfRequest{}); says(err) != "FailedPrecondition too_large" {
		t.Errorf("over the limit: %v", err)
	}
}
