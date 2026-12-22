package reports_test

import (
	"context"
	"encoding/csv"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// exclude marks a module as not counting (UJ-14.S22).
func (s *site) exclude(title string) {
	s.t.Helper()
	s.exec(`UPDATE modules SET excluded_from_evaluation = true WHERE title = $1`, title)
}

// UJ-14.E15, UJ-17.S108: a marked module is in no sum and on no report, unless the level of the student shows such modules; then it stands
// under Nicht gezählt with its status. By hand: without Klassenrat (1 WS, completed) 19.5 WS enrolled, 18 completed, 12 of 13 modules.
func TestAModuleThatDoesNotCount(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	s.exclude("Klassenrat")
	s.exclude("Lernzeit")
	listed := func(list []*epochsv1.UncountedModule) string {
		var out []string
		for _, u := range list {
			out = append(out, u.Title+" "+strings.TrimPrefix(u.Reason.String(), "UNCOUNTED_REASON_")+" "+strings.TrimPrefix(u.Status.String(), "COMPLETION_STATUS_"))
		}
		return strings.Join(out, ", ")
	}
	r := s.must(nora, 2)
	if figures(r.Figures) != "195/180/0/15 13/12/0/1 92% ws" || listed(r.Uncounted) != "" ||
		slices.ContainsFunc(r.Modules, func(m *epochsv1.ReportModule) bool { return m.Title == "Klassenrat" }) {
		t.Errorf("the epoch: %s, %s", figures(r.Figures), listed(r.Uncounted))
	}
	y := s.mustYear(nora)
	if figures(y.Figures) != figures(r.Figures) || len(y.Epochs[1].Uncounted) != 0 {
		t.Errorf("the year: %s", figures(y.Figures))
	}
	lukas := s.as(s.user("Lukas Meier"))
	if row := rowOf(s.coachStats(lukas, &epochsv1.GetCoachStatisticsRequest{}).Statistics, "Norah Keller"); figures(row.Figures) != figures(r.Figures) {
		t.Errorf("the coach's statistics: %s", figures(row.Figures))
	}
	school := s.schoolStats(lukas, &epochsv1.GetSchoolStatisticsRequest{})
	if row := rowOf(school.Statistics, "Norah Keller"); figures(row.Figures) != figures(r.Figures) {
		t.Errorf("the school's statistics: %s", figures(row.Figures))
	}
	if x := subjectOf(school, ""); x.Figures.Modules != 1 || x.Offerings != 1 {
		t.Errorf("without a subject only Chor counts: %v", x)
	}
	// The level shows such modules.
	s.exec(`INSERT INTO level_evaluations (level_id, mode, shows_excluded_modules, updated_at) SELECT level_id, 'COMPLETION_SHEET', true, $1 FROM school_levels WHERE name = 'Orientierungsschule'`, s.clock.Now())
	r = s.must(nora, 2)
	if figures(r.Figures) != "195/180/0/15 13/12/0/1 92% ws" || listed(r.Uncounted) != "Lernzeit STUDY_TIME UNSPECIFIED, Klassenrat EXCLUDED COMPLETED" {
		if listed(r.Uncounted) != "Klassenrat EXCLUDED COMPLETED, Lernzeit STUDY_TIME UNSPECIFIED" {
			t.Errorf("shown: %s, %s", figures(r.Figures), listed(r.Uncounted))
		}
	}
	f, err := s.epochPDF(s.account(nora), "", 2)
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "epoch-excluded.pdf", f.Data)
	if all := strings.Join(linesOf(f.Data), " "); !strings.Contains(all, "Klassenrat · zählt nicht · Abgeschlossen") {
		t.Errorf("the PDF: %s", all)
	}
}

func (s *site) schoolStats(ctx context.Context, req *epochsv1.GetSchoolStatisticsRequest) *epochsv1.SchoolStatistics {
	s.t.Helper()
	r, err := s.svc.GetSchoolStatistics(ctx, req)
	if err != nil {
		s.t.Fatal(err)
	}
	return r.Statistics
}

func subjectOf(st *epochsv1.SchoolStatistics, name string) *epochsv1.SubjectStatistics {
	for _, x := range st.Subjects {
		if x.Name == name && (name != "" || x.Group == epochsv1.SubjectGroup_SUBJECT_GROUP_NONE) {
			return x
		}
	}
	return &epochsv1.SubjectStatistics{Figures: &epochsv1.ReportFigures{}}
}

// UJ-17.S56, S109: every student of the school with the figures of her report, for all grades or some; the sums by subject over the same
// students. By hand in Epoch 2: Deutsch has Norah's two modules, 3 WS enrolled and 1.5 completed, and Jonas' third enrolment in the same
// offering Deutsch: Erzählen (1.5 WS): three enrolments in two offerings, two completed, one not, 3 WS completed.
func TestSchoolStatistics(t *testing.T) {
	s := newSite(t)
	_, jonas, _, _ := s.lukasGroup()
	erzaehlen := s.id(`SELECT o.offering_id::text FROM module_offerings o JOIN modules m USING (module_id) WHERE m.title = 'Deutsch: Erzählen' ORDER BY o.created_at DESC LIMIT 1`)
	s.enrol(jonas, erzaehlen, 2, done)
	admin := s.staff(authz.RoleSchoolAdmin)
	all := s.schoolStats(admin, &epochsv1.GetSchoolStatisticsRequest{})
	enrolled := s.n(`SELECT count(DISTINCT student_id) FROM student_enrollments WHERE active_period && '[2026-10-26,2026-12-19)'::daterange`)
	// Leo has feedback, set by hand, and so have the children of the Kindergarten.
	small := s.n(`SELECT count(DISTINCT student_id) FROM student_enrollments WHERE active_period && '[2026-10-26,2026-12-19)'::daterange AND grade BETWEEN 1 AND 2`)
	if len(all.Statistics.Rows)+len(all.Statistics.Feedback) != enrolled || len(all.Statistics.Feedback) != small+1 || int(all.Statistics.Summary.Students) != len(all.Statistics.Rows) {
		t.Errorf("%d rows and %d with feedback of %d students", len(all.Statistics.Rows), len(all.Statistics.Feedback), enrolled)
	}
	if n := rowOf(all.Statistics, "Norah Keller"); figures(n.Figures) != "205/190/0/15 14/13/0/1 93% ws" || n.CoachName != "Lukas Meier" {
		t.Errorf("Norah: %s, %s", figures(n.Figures), n.CoachName)
	}
	if x := subjectOf(all, "Deutsch"); x.Offerings != 2 || figures(x.Figures) != "45/30/0/15 3/2/0/1 67% ws" {
		t.Errorf("Deutsch: %d offerings, %s", x.Offerings, figures(x.Figures))
	}
	// The six modules of Mael (five) and Jonas (Projekt) and Norah's Chor and Klassenrat have no subject; Leo's feedback offerings count nowhere.
	if x := subjectOf(all, ""); x.Figures.Modules != 8 || x.Offerings != 8 {
		t.Errorf("without a subject: %v", x)
	}
	if last := all.Subjects[len(all.Subjects)-1]; last.Group != epochsv1.SubjectGroup_SUBJECT_GROUP_SELF || last.Offerings != 0 || last.Figures.Modules != 1 {
		t.Errorf("the self modules: %v", last)
	}
	var modules int32
	for _, r := range all.Statistics.Rows {
		modules += r.Figures.Modules
	}
	for _, x := range all.Subjects {
		modules -= x.Figures.Modules
	}
	if modules != 0 {
		t.Errorf("the subjects hold %d enrolments less than the students", modules)
	}

	// One grade: only its students, in both views; the count of a grade without anybody is empty.
	grade := int32(s.n(`SELECT grade FROM student_enrollments WHERE student_id = $1::uuid`, jonas))
	if !slices.Contains(all.Grades, grade) || !slices.IsSorted(all.Grades) {
		t.Errorf("the grades %v", all.Grades)
	}
	some := s.schoolStats(admin, &epochsv1.GetSchoolStatisticsRequest{Grades: []int32{grade}})
	in := s.n(`SELECT count(DISTINCT student_id) FROM student_enrollments WHERE active_period && '[2026-10-26,2026-12-19)'::daterange AND grade = $1`, grade)
	if len(some.Statistics.Rows) != in || rowOf(some.Statistics, "Jonas Flury") == nil || !slices.Equal(some.Grades, all.Grades) || subjectOf(some, "Theater").Figures.Modules != 0 {
		t.Errorf("grade %d: %d rows of %d", grade, len(some.Statistics.Rows), in)
	}
	if none := s.schoolStats(admin, &epochsv1.GetSchoolStatisticsRequest{Grades: []int32{12}}); len(none.Statistics.Rows) != 0 || len(none.Subjects) != 0 {
		t.Errorf("nobody is in grade 12: %d rows", len(none.Statistics.Rows))
	}
	// The year sums the epochs that have started and is preliminary.
	year := s.schoolStats(admin, &epochsv1.GetSchoolStatisticsRequest{WholeYear: true})
	if year.Statistics.State != epochsv1.ReportState_REPORT_STATE_RUNNING || figures(rowOf(year.Statistics, "Norah Keller").Figures) != "205/190/0/15 14/13/0/1 93% ws" ||
		figures(subjectOf(year, "Deutsch").Figures) != "45/30/0/15 3/2/0/1 67% ws" {
		t.Errorf("the year: %v", year.Statistics.State)
	}
}

// @UJ-16.E14
// UJ-16.E14 (PROFILES §3): every teacher and the school admin read the statistics of the school and any teacher's list; the secretary, the
// family and nobody do not.
func TestWhoReadsSchoolStatistics(t *testing.T) {
	s := newSite(t)
	s.lukasGroup()
	petra := s.user("Petra Lang")
	calls := map[string]func(ctx context.Context) error{
		"statistics": func(ctx context.Context) error {
			_, err := s.svc.GetSchoolStatistics(ctx, &epochsv1.GetSchoolStatisticsRequest{})
			return err
		},
		"PDF": func(ctx context.Context) error {
			_, err := s.svc.GetSchoolStatisticsPdf(ctx, &epochsv1.GetSchoolStatisticsPdfRequest{})
			return err
		},
		"list": func(ctx context.Context) error {
			_, err := s.svc.ListTeacherYear(ctx, &epochsv1.ListTeacherYearRequest{TeacherUserId: petra})
			return err
		},
		"CSV": func(ctx context.Context) error {
			_, err := s.svc.ExportTeacherYear(ctx, &epochsv1.ExportTeacherYearRequest{TeacherUserId: petra})
			return err
		},
	}
	for who, x := range map[string]struct {
		ctx  context.Context
		want string
	}{
		"a teacher": {s.as(s.user("Lukas Meier")), ""}, "the school admin": {s.staff(authz.RoleSchoolAdmin), ""},
		"the secretary": {s.staff(authz.RoleSecretary), "PermissionDenied permission denied"},
		"a guardian":    {s.guardian(s.student("Norah Keller"), false), "PermissionDenied permission denied"},
		"nobody":        {context.Background(), "Unauthenticated no session"},
	} {
		for what, call := range calls {
			if err := call(x.ctx); says(err) != x.want {
				t.Errorf("%s, %s: %v", who, what, err)
			}
		}
	}
	admin := s.staff(authz.RoleSchoolAdmin)
	if n := s.n(`SELECT count(*) FROM admin_audit_log WHERE action = 'REPORT_EXPORTED' AND subject_kind = 'SCHOOL' AND after_value = 'school-epoch=2'`); n != 1 {
		t.Errorf("%d audit rows of the school admin's one file", n)
	}
	for want, req := range map[string]*epochsv1.GetSchoolStatisticsRequest{"InvalidArgument grades": {Grades: []int32{13}}, "InvalidArgument epoch_id": {EpochId: "x"},
		"NotFound year": {WholeYear: true, YearId: newKey()}} {
		if _, err := s.svc.GetSchoolStatistics(admin, req); says(err) != want {
			t.Errorf("%q, want %q", says(err), want)
		}
	}
	if _, err := s.svc.GetSchoolStatisticsPdf(admin, &epochsv1.GetSchoolStatisticsPdfRequest{EpochId: s.epoch(5)}); says(err) != "FailedPrecondition not_started" {
		t.Errorf("a planned epoch: %v", err)
	}
	for want, req := range map[string]*epochsv1.ListTeacherYearRequest{"InvalidArgument teacher_user_id": {TeacherUserId: "x"}, "NotFound teacher": {TeacherUserId: newKey()},
		"InvalidArgument year_id": {YearId: "x"}} {
		if _, err := s.svc.ListTeacherYear(admin, req); says(err) != want {
			t.Errorf("%q, want %q", says(err), want)
		}
	}
}

// UJ-17.S56: both views as PDFs with the figures of the screen; a large school stays within one answer.
func TestSchoolStatisticsPDF(t *testing.T) {
	s := newSite(t)
	s.lukasGroup()
	admin := s.staff(authz.RoleSchoolAdmin)
	for _, x := range []struct {
		name string
		req  *epochsv1.GetSchoolStatisticsPdfRequest
		want []string
	}{
		{"schulstatistik-epoche-2-person.pdf", &epochsv1.GetSchoolStatisticsPdfRequest{}, []string{"Schulstatistik Epoche 2, pro Person", "Norah Keller", "20,5", "Alle", "Leo Keller"}},
		{"schulstatistik-epoche-2-fach.pdf", &epochsv1.GetSchoolStatisticsPdfRequest{BySubject: true, Grades: []int32{10, 11}}, []string{"Schulstatistik Epoche 2, pro Fach"}},
		{"schulstatistik-2026-27-person.pdf", &epochsv1.GetSchoolStatisticsPdfRequest{WholeYear: true}, []string{"Schulstatistik Schuljahr 2026/27, pro Person", "Vorläufig · Stand 19.12.2026"}},
	} {
		r, err := s.svc.GetSchoolStatisticsPdf(admin, x.req)
		if err != nil {
			t.Fatal(err)
		}
		keep(t, x.name, r.File.Data)
		if r.File.FileName != x.name || !strings.Contains(string(r.File.Data), "/MediaBox [0 0 595.28 841.89]") {
			t.Errorf("%s, want %s", r.File.FileName, x.name)
		}
		has(t, linesOf(r.File.Data), x.want...)
	}
}

// UJ-16.S27: one row per student of the teacher with the modules of each epoch; a trial and study time are left out, a withdrawn module and an
// open one are named, and a level with feedback shows its texts instead of a status. The CSV holds the same rows.
func TestTeacherYear(t *testing.T) {
	s := newSite(t)
	nora, jonas, _, leo := s.lukasGroup()
	petra := s.user("Petra Lang")
	first := s.offer(1, mod{"Schulband", "", "", 10})
	gone := s.enrol(nora, first, 1, open)
	s.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'WITHDRAWN', cancelled_at = $2 WHERE enrolment_id = $1::uuid`, gone, s.clock.Now())
	trial := s.enrol(jonas, first, 1, open)
	s.exec(`UPDATE enrolments SET trial = true WHERE enrolment_id = $1::uuid`, trial)
	s.take(jonas, 3, mod{"Robotik", "", "", 10}, open)
	// Two children on a feedback level in one offering: its general part comes once.
	elin := s.student("Elin Bucher")
	s.level(elin, "Kindergarten")
	singen := s.id(`SELECT o.offering_id::text FROM module_offerings o JOIN modules m USING (module_id) WHERE m.title = 'Singen'`)
	s.enrol(elin, singen, 2, open)
	s.exec(`INSERT INTO offering_feedback (offering_id, general_text, updated_at) SELECT o.offering_id, 'Wir haben gesungen.', $1 FROM module_offerings o JOIN modules m USING (module_id) WHERE m.title = 'Singen'`, s.clock.Now())
	r, err := s.svc.ListTeacherYear(s.as(s.user("Lukas Meier")), &epochsv1.ListTeacherYearRequest{TeacherUserId: petra})
	if err != nil {
		t.Fatal(err)
	}
	y := r.Year
	if y.Teacher.Name != "Petra Lang" || len(y.Epochs) != 5 || len(y.Students) != 5 || len(y.Teachers) == 0 || len(y.GeneralTexts) != 1 || y.Total != 5 {
		t.Fatalf("%v, %d students", y.Teacher, len(y.Students))
	}
	of := func(id string) string {
		var out []string
		for _, st := range y.Students {
			for _, m := range st.Modules {
				if st.StudentId == id && (m.Title == "Schulband" || m.Title == "Holzwerkstatt II" || m.Title == "Robotik" || m.Title == "Singen" || m.Title == "Lernzeit") {
					state := strings.TrimPrefix(m.Status.String(), "COMPLETION_STATUS_")
					if m.Withdrawn {
						state = "withdrawn"
					}
					if m.Feedback {
						state = "feedback"
						for _, x := range y.GeneralTexts {
							if x.OfferingId == m.OfferingId {
								state += " " + x.Text
							}
						}
					}
					out = append(out, m.Title+": "+state+" "+m.Comment)
				}
			}
		}
		return strings.Join(out, "; ")
	}
	if got := of(nora); got != "Schulband: withdrawn ; Holzwerkstatt II: COMPLETED Sorgfältig gearbeitet." {
		t.Errorf("Norah: %s", got)
	}
	if got := of(jonas); got != "Robotik: UNSPECIFIED " {
		t.Errorf("Jonas: %s", got)
	}
	if got := of(leo); got != "Singen: feedback Wir haben gesungen. Er war dabei." {
		t.Errorf("Leo: %s", got)
	}
	if !slices.IsSortedFunc(y.Students, func(a, b *epochsv1.YearStudent) int { return strings.Compare(a.ClassName, b.ClassName) }) {
		t.Error("by class")
	}

	f, err := s.svc.ExportTeacherYear(s.as(petra), &epochsv1.ExportTeacherYearRequest{})
	if err != nil {
		t.Fatal(err)
	}
	text, ok := strings.CutPrefix(string(f.File.Data), "\xef\xbb\xbf")
	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil || !ok || strings.Join(rows[0], ",") != "external_id,name,class,coach,epoch,module_code,status,comment,feedback,general_feedback" || int(f.File.Rows) != len(rows)-1 {
		t.Fatalf("the file: %v, %v", rows[0], err)
	}
	want := map[string]bool{"Norah Keller 1 WITHDRAWN   ": true, "Norah Keller 2 COMPLETED Sorgfältig gearbeitet.  ": true, "Jonas Flury 3 OPEN   ": true,
		"Leo Keller 2 FEEDBACK  Er war dabei. ": true}
	modules, general := 0, 0
	for _, x := range rows[1:] {
		if x[9] != "" {
			general++
		}
		delete(want, strings.Join([]string{x[1], x[4], x[6], x[7], x[8], x[9]}, " "))
		if x[0] == "" {
			t.Errorf("no external_id: %v", x)
		}
	}
	for _, st := range y.Students {
		modules += len(st.Modules)
	}
	if len(want) != 0 || modules != len(rows)-1 || general != 1 {
		t.Errorf("missing %v, %d modules and %d rows, the general part %d times", want, modules, len(rows)-1, general)
	}
	// Somebody who teaches nothing sees an empty list, and the school admin the first teacher.
	idle := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id NOT IN (SELECT user_id FROM module_offering_teachers) ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher))
	if r, err := s.svc.ListTeacherYear(s.as(idle), &epochsv1.ListTeacherYearRequest{}); err != nil || r.Year.Teacher != nil || len(r.Year.Students) != 0 {
		t.Errorf("teaches nothing: %v, %v", r.GetYear().GetTeacher(), err)
	}
	if r, err := s.svc.ListTeacherYear(s.staff(authz.RoleSchoolAdmin), &epochsv1.ListTeacherYearRequest{}); err != nil || r.Year.Teacher == nil {
		t.Errorf("the school admin: %v", err)
	}
}
