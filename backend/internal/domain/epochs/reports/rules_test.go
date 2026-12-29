package reports_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/reports"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func (s *site) schoolPDF(req *epochsv1.GetSchoolStatisticsPdfRequest) string {
	s.t.Helper()
	r, err := s.svc.GetSchoolStatisticsPdf(s.staff(authz.RoleSchoolAdmin), req)
	if err != nil {
		s.t.Fatal(err)
	}
	return strings.Join(linesOf(r.File.Data), "\n")
}

// Who is in the average of a year (REQ-CUST-ACAD-019). By hand in the closing week of Epoch 2: Jonas completed 20.8 WS in Epoch 1; Norah joined
// on 26 October, so her 20.5 WS lie in the epoch that runs, and all other coachees left before the school year's first epoch was over or are not
// here. The average is Jonas' 20.8 WS, not (20.8 + 0) / 2.
func TestWhoIsInTheAverageOfAYear(t *testing.T) {
	s := newSite(t)
	nora, jonas := s.student("Norah Keller"), s.student("Jonas Flury")
	s.take(jonas, 1, mod{"A1", "", "", 208}, done)
	s.take(jonas, 2, mod{"A2", "", "", 200}, open)
	s.take(nora, 2, mod{"B2", "", "", 205}, open)
	s.exec(`DELETE FROM student_enrollments se USING classes c WHERE c.class_id = se.class_id AND coalesce(se.coach_user_id, c.class_teacher_user_id) = $1::uuid
		AND se.student_id NOT IN ($2::uuid, $3::uuid)`, s.user("Lukas Meier"), nora, jonas)
	s.stay(nora, "2026-10-26", "2027-07-02")
	lukas := s.as(s.user("Lukas Meier"))
	year := &epochsv1.GetCoachStatisticsRequest{WholeYear: true}
	s.at(2026, 12, 14)
	st := s.coachStats(lukas, year).Statistics
	if sum := st.Summary; sum.Students != 2 || sum.WithHours != 2 || sum.Averaged != 1 || sum.AverageCompletedTenths != 208 || sum.AverageEnrolledTenths != 208 {
		t.Errorf("one of two has an epoch that is over: %v", sum)
	}
	if n, j := rowOf(st, "Norah Keller"), rowOf(st, "Jonas Flury"); n.AveragedEpochs != 0 || j.AveragedEpochs != 1 || j.AverageCompletedTenths != 208 {
		t.Errorf("Norah %d, Jonas %d epochs", n.AveragedEpochs, j.AveragedEpochs)
	}
	// In Epoch 2 nothing is recorded yet: no average completed, but one enrolled, (20 + 20.5) / 2 = 20.3 WS.
	if sum := s.coachStats(lukas, &epochsv1.GetCoachStatisticsRequest{}).Statistics.Summary; sum.Averaged != 0 || sum.AverageEnrolledTenths != 203 {
		t.Errorf("the running epoch: %v", sum)
	}
	// In Epoch 1 nothing is over: no average anywhere, on the screen and in the PDFs.
	s.at(2026, 9, 1)
	if sum := s.coachStats(lukas, year).Statistics.Summary; sum.Averaged != 0 || sum.AverageCompletedTenths != 0 {
		t.Errorf("in Epoch 1: %v", sum)
	}
	if text := s.schoolPDF(&epochsv1.GetSchoolStatisticsPdfRequest{WholeYear: true}); strings.Contains(text, "(Ø ") || strings.Contains(text, "Ø 0") {
		t.Errorf("an average of nothing in the PDF of the school:\n%s", text)
	}
	f, err := s.svc.GetYearReportPdf(lukas, &epochsv1.GetYearReportPdfRequest{StudentId: jonas})
	if err != nil {
		t.Fatal(err)
	}
	if lines := linesOf(f.File.Data); strings.Contains(strings.Join(lines, "\n"), "Ø pro Epoche\n0 WS") {
		t.Errorf("an average of nothing in the report: %v", lines)
	}
}

// An epoch that is over and in which a student held no module counts with 0, because she had a target in it; one whose modules have no weekly
// hours is left out. By hand: Epoch 1 nothing, Epoch 2 with 21 of 21 WS, Epoch 3 only modules without hours: (0 + 21) / 2 = 10.5 WS against
// the average of the targets, 8.5 below: 22-24 of the plan of Epoch 2, and 16-18 of Epoch 1, for which nobody set another one.
func TestAnEpochWithoutAModule(t *testing.T) {
	s := newSite(t)
	jonas := s.student("Jonas Flury")
	s.take(jonas, 2, mod{"A2", "", "", 210}, done)
	s.take(jonas, 3, mod{"Kochen", "", "", 0}, done)
	s.at(2027, 3, 1)
	if r := s.mustYear(jonas); r.AverageTenths != 105 || target(r.Target) != "190-210 UNDER 85" || r.Epochs[0].Target != nil {
		t.Errorf("average %d, %s, Epoch 1 %s", r.AverageTenths, target(r.Target), target(r.Epochs[0].Target))
	}
}

// shows makes the reports of a level list the modules that do not count.
func (s *site) shows(level string) {
	s.t.Helper()
	s.exec(`INSERT INTO level_evaluations (level_id, mode, shows_excluded_modules, updated_at) SELECT level_id, 'COMPLETION_SHEET', true, $2 FROM school_levels WHERE name = $1`, level, s.clock.Now())
}

func listed(r *epochsv1.EpochReport) string {
	var out []string
	for _, u := range r.Uncounted {
		out = append(out, u.Title+" "+strings.TrimPrefix(u.Reason.String(), "UNCOUNTED_REASON_"))
	}
	return strings.Join(out, ", ")
}

// A level set by hand from a day on never changes the report of an epoch that is over (UJ-17.S101): Epoch 2 keeps the level it was lived on,
// with what that level shows and the target it gives, Epoch 3 has the new one.
func TestALevelByHandLeavesThePastAlone(t *testing.T) {
	s := newSite(t)
	jonas := s.student("Jonas Flury")
	s.take(jonas, 2, mod{"Klassenrat", "", "", 10}, done)
	s.take(jonas, 3, mod{"Klassenrat", "", "", 10}, done)
	s.exclude("Klassenrat")
	s.shows("Orientierungsschule")
	s.exec(`DELETE FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, jonas, s.epoch(1))
	s.at(2027, 3, 1)
	past, first := s.must(jonas, 2), target(s.must(jonas, 1).Target)
	s.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at, from_day)
		SELECT $1::uuid, y.academic_year_id, l.level_id, $2, '2027-01-04' FROM academic_years y, school_levels l WHERE y.period @> '2026-12-19'::date AND l.name = 'Kindergarten'`,
		jonas, s.clock.Now())
	if r := s.must(jonas, 2); listed(past) != "Klassenrat EXCLUDED" || listed(r) != listed(past) || target(r.Target) != target(past.Target) {
		t.Errorf("Epoch 2 after the change: %q, before %q", listed(r), listed(past))
	}
	if got := target(s.must(jonas, 1).Target); got != first {
		t.Errorf("the target of Epoch 1 without a plan: %s, before %s", got, first)
	}
	if r := s.must(jonas, 3); listed(r) != "" {
		t.Errorf("Epoch 3 began on the new level: %q", listed(r))
	}
}

// A student who left in the epoch keeps the last level she had in it, also when nobody asks before she is gone.
func TestALevelOfAStudentWhoLeft(t *testing.T) {
	s := newSite(t)
	finn := s.student("Finn Gerber")
	s.take(finn, 2, mod{"Klassenrat", "", "", 10}, done)
	s.exclude("Klassenrat")
	s.shows("Orientierungsschule")
	s.stay(finn, "2026-08-17", "2026-11-27")
	if r := s.must(finn, 2); listed(r) != "Klassenrat EXCLUDED" {
		t.Errorf("listed: %q", listed(r))
	}
}

// A module that does not count and was withdrawn, is a trial or study time is listed as what it is; an Angebot has its own kind and counts as a
// module without hours.
func TestTheTrueStateOfAModuleThatDoesNotCount(t *testing.T) {
	s := newSite(t)
	jonas := s.student("Jonas Flury")
	gone := s.take(jonas, 2, mod{"Chorprobe", "", "", 10}, open)
	s.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'WITHDRAWN', cancelled_at = '2026-11-20 10:00+01' WHERE enrolment_id = $1::uuid`, gone)
	trial := s.take(jonas, 2, mod{"Theaterprobe", "", "", 10}, open)
	s.exec(`UPDATE enrolments SET trial = true WHERE enrolment_id = $1::uuid`, trial)
	s.take(jonas, 2, mod{"Stille Zeit", "", "STUDY_TIME", 0}, open)
	s.take(jonas, 2, mod{"Klassenrat", "", "", 10}, open)
	s.take(jonas, 2, mod{"Schach", "", "OFFER", 0}, done)
	for _, m := range []string{"Chorprobe", "Theaterprobe", "Stille Zeit", "Klassenrat"} {
		s.exclude(m)
	}
	if r := s.must(jonas, 2); listed(r) != "" {
		t.Errorf("a level that does not show them: %q", listed(r))
	}
	s.shows("Orientierungsschule")
	r := s.must(jonas, 2)
	got := map[string]*epochsv1.UncountedModule{}
	for _, u := range r.Uncounted {
		got[u.Title] = u
	}
	if u := got["Chorprobe"]; u.GetReason() != epochsv1.UncountedReason_UNCOUNTED_REASON_WITHDRAWN || u.EndedOn.GetDay() != 20 {
		t.Errorf("withdrawn: %v", u)
	}
	if len(got) != 4 || got["Theaterprobe"].GetReason() != epochsv1.UncountedReason_UNCOUNTED_REASON_TRIAL ||
		got["Stille Zeit"].GetReason() != epochsv1.UncountedReason_UNCOUNTED_REASON_STUDY_TIME || got["Klassenrat"].GetReason() != epochsv1.UncountedReason_UNCOUNTED_REASON_EXCLUDED {
		t.Errorf("the reasons: %s", listed(r))
	}
	if len(r.Modules) != 1 || r.Modules[0].Kind != epochsv1.ModuleKind_MODULE_KIND_OFFER || figures(r.Figures) != "0/0/0/0 1/1/0/0 100% modules" {
		t.Errorf("the Angebot: %v, %s", r.Modules, figures(r.Figures))
	}
	// The kind it was lived with decides, not the one the module has today.
	s.exec(`UPDATE module_offerings o SET kind = 'GUIDED' FROM modules m WHERE m.module_id = o.module_id AND m.title = 'Schach'`)
	if r := s.must(jonas, 2); r.Modules[0].Kind != epochsv1.ModuleKind_MODULE_KIND_GUIDED {
		t.Errorf("as it was held: %v", r.Modules[0].Kind)
	}
}

// pupils adds n students of one class with Petra Lang's offering "Chor der Schule" in Epoch 2, each with a comment of 500 characters.
func (s *site) pupils(n int) {
	s.t.Helper()
	offering := s.offer(2, mod{"Chor der Schule", "", "", 10})
	s.exec(`
		WITH st AS (
		    INSERT INTO students (first_name, last_name, preferred_locale, external_source, external_id, created_at, updated_at)
		    SELECT 'Kind', 'Nummer ' || lpad(g::text, 3, '0'), 'de-CH', 'test', 'big-' || g, $2, $2 FROM generate_series(1, $1) g RETURNING student_id),
		se AS (
		    INSERT INTO student_enrollments (student_id, class_id, grade, active_period)
		    SELECT st.student_id, c.class_id, 10, daterange('2026-08-17', '2027-07-03') FROM st, (SELECT class_id FROM classes WHERE name = 'OS 7/8' LIMIT 1) c RETURNING student_id),
		pl AS (
		    INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at)
		    SELECT student_id, $3::uuid, 'CONFIRMED', 22, 24, $2, $2 FROM se RETURNING plan_id),
		en AS (
		    INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at) SELECT plan_id, $4::uuid, 'CONFIRMED', $2, $2 FROM pl RETURNING enrolment_id)
		INSERT INTO module_completions (enrolment_id, status, comment, recorded_at) SELECT enrolment_id, 'COMPLETED', repeat('ä', 500), $2 FROM en`,
		n, s.clock.Now(), s.epoch(2), offering)
}

// A school of 200 more students: the statistics and the PDFs fit into an answer, and the list of a teacher and its CSV come in parts that are
// whole together, each student once.
func TestTwoHundredStudents(t *testing.T) {
	s := newSite(t)
	s.pupils(200)
	petra := s.user("Petra Lang")
	admin := s.staff(authz.RoleSchoolAdmin)
	const limit = 256 << 10
	for _, year := range []bool{false, true} {
		r := s.schoolStats(admin, &epochsv1.GetSchoolStatisticsRequest{WholeYear: year})
		if size := protoSize(r); len(r.Statistics.Rows) < 200 || size > limit {
			t.Errorf("year %v: %d rows in %d bytes", year, len(r.Statistics.Rows), size)
		}
		if text := s.schoolPDF(&epochsv1.GetSchoolStatisticsPdfRequest{WholeYear: year}); !strings.Contains(text, "Kind Nummer 200") {
			t.Errorf("year %v: the last student is missing in the PDF", year)
		}
	}

	list := func() (students, calls int) {
		t.Helper()
		seen := map[string]bool{}
		for offset := int32(0); calls == 0 || offset > 0; calls++ {
			r, err := s.svc.ListTeacherYear(admin, &epochsv1.ListTeacherYearRequest{TeacherUserId: petra, EpochId: s.epoch(2), Offset: offset})
			if err != nil || protoSize(r) > limit || int(r.Year.Total) < 200 || (r.Year.Next != 0 && r.Year.Next <= offset) {
				t.Fatalf("offset %d: %v, %d bytes, next %d", offset, err, protoSize(r), r.GetYear().GetNext())
			}
			for _, st := range r.Year.Students {
				if seen[st.StudentId] {
					t.Errorf("%s twice", st.Name)
				}
				seen[st.StudentId] = true
			}
			offset = r.Year.Next
		}
		return len(seen), calls
	}
	export := func() (file string, parts int) {
		t.Helper()
		var rows int32
		for offset := int32(0); parts == 0 || offset > 0; parts++ {
			r, err := s.svc.ExportTeacherYear(s.as(petra), &epochsv1.ExportTeacherYearRequest{EpochId: s.epoch(2), Offset: offset})
			if err != nil || len(r.File.Data) > limit {
				t.Fatalf("offset %d: %v, %d bytes", offset, err, len(r.GetFile().GetData()))
			}
			file, rows, offset = file+string(r.File.Data), rows+r.File.Rows, r.Next
		}
		if got := strings.Count(file, "\n") - 1; int(rows) < 200 || got != int(rows) || strings.Count(file, "external_id") != 1 {
			t.Errorf("%d rows, %d lines in %d parts", rows, got, parts)
		}
		return file, parts
	}
	students, calls := list()
	whole, parts := export()
	if students < 200 || calls != 1 || parts != 1 {
		t.Errorf("%d students in %d calls, the file in %d parts", students, calls, parts)
	}
	if n := s.n(`SELECT count(*) FROM admin_audit_log WHERE action = 'REPORT_EXPORTED' AND subject_id = $1::uuid AND after_value = 'teacher-year=2026/27, E2' AND actor_user_id = $1::uuid`,
		petra); n != 1 {
		t.Errorf("%d entries of the audit trail", n)
	}
	// Over the limit nothing is refused: the parts together are the same list and the same file, in the trail once.
	defer reports.SetMaxPDF(50 << 10)()
	if n, calls := list(); n != students || calls < 4 {
		t.Errorf("in parts: %d students of %d in %d calls", n, students, calls)
	}
	if file, parts := export(); file != whole || parts < 4 {
		t.Errorf("in %d parts the file differs", parts)
	}
	if n := s.n(`SELECT count(*) FROM admin_audit_log WHERE action = 'REPORT_EXPORTED' AND after_value = 'teacher-year=2026/27, E2'`); n != 2 {
		t.Errorf("%d entries for two downloads", n)
	}
	// Who asks for a later part alone leaves an entry too, once.
	for range 2 {
		if _, err := s.svc.ExportTeacherYear(admin, &epochsv1.ExportTeacherYearRequest{TeacherUserId: petra, EpochId: s.epoch(2), Offset: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.n(`SELECT count(*) FROM admin_audit_log WHERE action = 'REPORT_EXPORTED' AND subject_id = $1::uuid AND actor_user_id <> $1::uuid`, petra); n != 1 {
		t.Errorf("%d entries for a later part alone", n)
	}
	for want, req := range map[string]*epochsv1.ListTeacherYearRequest{"InvalidArgument epoch_id": {TeacherUserId: petra, EpochId: "x"}, "NotFound epoch": {TeacherUserId: petra, EpochId: newKey()},
		"InvalidArgument offset": {TeacherUserId: petra, Offset: -1}} {
		if _, err := s.svc.ListTeacherYear(admin, req); says(err) != want {
			t.Errorf("%q, want %q", says(err), want)
		}
	}
	if r, err := s.svc.ListTeacherYear(admin, &epochsv1.ListTeacherYearRequest{TeacherUserId: petra, Offset: 9999}); err != nil || len(r.Year.Students) != 0 || r.Year.Next != 0 {
		t.Errorf("past the end: %v", fmt.Sprint(r, err))
	}
}
