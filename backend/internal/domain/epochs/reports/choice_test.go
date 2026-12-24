package reports_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func names(list []*epochsv1.ReportOption) string {
	var out []string
	for _, o := range list {
		out = append(out, o.Name)
	}
	return strings.Join(out, ", ")
}

func idOf(t *testing.T, list []*epochsv1.ReportOption, name string) string {
	t.Helper()
	at := slices.IndexFunc(list, func(o *epochsv1.ReportOption) bool { return o.Name == name })
	if at < 0 {
		t.Fatalf("no %s in %s", name, names(list))
	}
	return list[at].Id
}

// UJ-17.S151 (#470): the evaluations are narrowed to a site, a level there and a coach there; the choice holds the next time, on both views and in
// the PDFs, and a part that fits nobody is all.
func TestTheFilterOfTheEvaluations(t *testing.T) {
	s := newSite(t)
	s.exec(`INSERT INTO sites (name) VALUES ('Lernwil'), ('Spielhausen') ON CONFLICT DO NOTHING`)
	s.exec(`UPDATE classes SET site_id = (SELECT site_id FROM sites WHERE name = 'Lernwil') WHERE class_id IN (SELECT class_id FROM student_enrollments WHERE grade >= 9)`)
	s.exec(`UPDATE classes SET site_id = (SELECT site_id FROM sites WHERE name = 'Spielhausen') WHERE class_id IN (SELECT class_id FROM student_enrollments WHERE grade < 9)`)
	jonas := s.student("Jonas Flury")
	s.take(jonas, 2, mod{"A", "Mathematik", "", 200}, done)
	admin := s.staff(authz.RoleSchoolAdmin)
	school := func(c *epochsv1.ReportChoice) *epochsv1.SchoolStatistics {
		t.Helper()
		got, err := s.svc.GetSchoolStatistics(admin, &epochsv1.GetSchoolStatisticsRequest{Choice: c})
		if err != nil {
			t.Fatal(err)
		}
		return got.Statistics
	}
	all := school(nil)
	if names(all.Filter.Sites) != "Lernwil, Spielhausen" || len(all.Filter.Levels) < 2 || len(all.Filter.Coaches) < 3 {
		t.Fatalf("the filter: %v", all.Filter)
	}
	c := &epochsv1.ReportChoice{SiteId: idOf(t, all.Filter.Sites, "Lernwil")}
	there := school(c)
	c.LevelId = idOf(t, there.Filter.Levels, "Orientierungsschule")
	os := school(c)
	n, f := len(os.Statistics.Rows), len(os.Statistics.Feedback)
	if n+f == 0 || n+f >= len(all.Statistics.Rows)+len(all.Statistics.Feedback) || !slices.ContainsFunc(os.Statistics.Rows, func(r *epochsv1.StatisticsRow) bool { return r.StudentId == jonas }) {
		t.Fatalf("%d and %d of the level", n, f)
	}
	if len(os.Filter.Coaches) >= len(all.Filter.Coaches) || slices.ContainsFunc(os.Grades, func(g int32) bool { return g < 9 }) {
		t.Errorf("the coaches and the grades are those of the level: %s, %v", names(os.Filter.Coaches), os.Grades)
	}
	c.CoachUserId = idOf(t, os.Filter.Coaches, "Lukas Meier")
	if got := school(c); slices.ContainsFunc(got.Statistics.Rows, func(r *epochsv1.StatisticsRow) bool { return r.CoachName != "Lukas Meier" }) || len(got.Statistics.Rows) == 0 {
		t.Errorf("one coach: %v", got.Statistics.Rows)
	}

	keep := func(ctx context.Context, c *epochsv1.ReportChoice) error {
		_, err := s.svc.SaveReportChoice(ctx, &epochsv1.SaveReportChoiceRequest{IdempotencyKey: newKey(), Choice: c})
		return err
	}
	if err := keep(admin, &epochsv1.ReportChoice{SiteId: c.SiteId, LevelId: c.LevelId}); err != nil {
		t.Fatal(err)
	}
	if got := school(nil); len(got.Statistics.Rows) != n || got.Filter.Choice.LevelId != c.LevelId {
		t.Errorf("the choice was not kept: %v", got.Filter.Choice)
	}
	coach, err := s.svc.GetCoachStatistics(admin, &epochsv1.GetCoachStatisticsRequest{})
	if err != nil || coach.Filter.Choice.SiteId != c.SiteId || len(coach.Coaches) != len(os.Filter.Coaches) || int(coach.Coach.Coachees) != len(coach.Statistics.Rows)+len(coach.Statistics.Feedback) {
		t.Errorf("the coaches of the level: %v %v", coach, err)
	}
	// A coach whose coachees are elsewhere: all of them, and what was asked for is told, so that the page does not take it for given up.
	petra := s.as(s.user("Petra Lang"))
	s.exec(`UPDATE classes SET site_id = (SELECT site_id FROM sites WHERE name = 'Lernwil') WHERE class_id IN (SELECT class_id FROM student_enrollments
		WHERE coach_user_id = $1::uuid) OR class_teacher_user_id = $1::uuid`, s.user("Petra Lang"))
	away := &epochsv1.ReportChoice{SiteId: idOf(t, all.Filter.Sites, "Spielhausen"), CoachUserId: s.user("Lukas Meier")}
	if err := keep(petra, away); err != nil {
		t.Fatal(err)
	}
	hers, err := s.svc.GetCoachStatistics(petra, &epochsv1.GetCoachStatisticsRequest{})
	if err != nil || hers.Filter.Choice.SiteId != "" || !proto.Equal(hers.Filter.Asked, away) || len(hers.Statistics.Rows)+len(hers.Statistics.Feedback) == 0 {
		t.Errorf("her own coachees: %v %v", hers.GetFilter(), err)
	}
	if got, err := s.svc.GetSchoolStatistics(petra, &epochsv1.GetSchoolStatisticsRequest{}); err != nil || !proto.Equal(got.Statistics.Filter.Choice, away) {
		t.Errorf("the whole school after it: %v %v", got.GetStatistics().GetFilter(), err)
	}
	pdf, err := s.svc.GetSchoolStatisticsPdf(admin, &epochsv1.GetSchoolStatisticsPdfRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(linesOf(pdf.File.Data), " "); !strings.Contains(text, "Lernwil · Orientierungsschule") {
		t.Errorf("the PDF does not say what it is narrowed to:\n%s", text)
	}
	// A teacher has a choice of her own, and a level that nobody has at the site is all of them.
	lukas := s.as(s.user("Lukas Meier"))
	if got, err := s.svc.GetSchoolStatistics(lukas, &epochsv1.GetSchoolStatisticsRequest{}); err != nil || got.Statistics.Filter.Choice.SiteId != "" {
		t.Errorf("another person: %v", err)
	}
	if got := school(&epochsv1.ReportChoice{SiteId: idOf(t, all.Filter.Sites, "Spielhausen"), LevelId: c.LevelId}); got.Filter.Choice.LevelId != "" || len(got.Statistics.Rows)+len(got.Statistics.Feedback) == 0 {
		t.Errorf("a level that is not there: %v", got.Filter.Choice)
	}
	for why, err := range map[string]error{
		"InvalidArgument choice":             keep(admin, &epochsv1.ReportChoice{SiteId: "x"}),
		"NotFound choice":                    keep(admin, &epochsv1.ReportChoice{LevelId: newKey()}),
		"PermissionDenied permission denied": keep(s.staff(authz.RoleSecretary), &epochsv1.ReportChoice{}),
	} {
		if says(err) != why {
			t.Errorf("%s: %v", why, err)
		}
	}
	if _, err := s.svc.GetSchoolStatistics(admin, &epochsv1.GetSchoolStatisticsRequest{Choice: &epochsv1.ReportChoice{CoachUserId: "x"}}); says(err) != "InvalidArgument choice" {
		t.Errorf("a choice that is none: %v", err)
	}
	if _, err := s.svc.GetCoachStatistics(admin, &epochsv1.GetCoachStatisticsRequest{Choice: &epochsv1.ReportChoice{SiteId: "x"}}); says(err) != "InvalidArgument choice" {
		t.Errorf("a choice that is none: %v", err)
	}
}

// UJ-16.S91 UJ-02.S118 (#472): *Ziel drucken* is kept for the student and holds for both PDFs and the file of the group; the screen of the team always
// shows the target, the parents never read it.
func TestTheTargetIsPrintedOrNot(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	lukas, petra, mirjam, self := s.as(s.user("Lukas Meier")), s.as(s.user("Petra Lang")), s.guardian(nora, false), s.account(nora)
	set := func(ctx context.Context, print bool) error {
		_, err := s.svc.SetReportTargetPrint(ctx, &epochsv1.SetReportTargetPrintRequest{IdempotencyKey: newKey(), StudentId: nora, Print: print})
		return err
	}
	printed := func(ctx context.Context) (epoch, year bool) {
		t.Helper()
		a, err := s.epochPDF(ctx, nora, 2)
		if err != nil {
			t.Fatal(err)
		}
		b, err := s.yearPDF(ctx, nora)
		if err != nil {
			t.Fatal(err)
		}
		has := func(data []byte) bool { return slices.Contains(linesOf(data), "Ziel") }
		return has(a.Data), has(b.Data)
	}
	group := func() bool {
		t.Helper()
		f, err := s.svc.GetCoachReportsPdf(lukas, &epochsv1.GetCoachReportsPdfRequest{EpochId: s.epoch(2)})
		if err != nil {
			t.Fatal(err)
		}
		n := len(slices.DeleteFunc(linesOf(f.File.Data), func(l string) bool { return l != "Ziel" }))
		return n == int(f.File.Rows)*2
	}
	// overviews are the target and the standing of Nora in the overview of the group and in the statistics of the school.
	overviews := func() (out []string) {
		t.Helper()
		a, err := s.svc.GetCoachOverviewPdf(lukas, &epochsv1.GetCoachOverviewPdfRequest{EpochId: s.epoch(2)})
		if err != nil {
			t.Fatal(err)
		}
		b, err := s.svc.GetSchoolStatisticsPdf(lukas, &epochsv1.GetSchoolStatisticsPdfRequest{EpochId: s.epoch(2)})
		if err != nil {
			t.Fatal(err)
		}
		for _, data := range [][]byte{a.File.Data, b.File.Data} {
			l := linesOf(data)
			i := slices.Index(l, "Norah Keller")
			out = append(out, strings.Join(l[i:i+9], "|"))
		}
		return out
	}
	for _, o := range overviews() {
		if !strings.Contains(o, "–18|") && !strings.Contains(o, "–24|") {
			t.Errorf("at first the overviews have it: %s", o)
		}
	}
	if e, y := printed(lukas); !e || !y || !group() {
		t.Errorf("at first it is printed: %t %t", e, y)
	}
	if err := set(petra, false); says(err) != "PermissionDenied coachee" {
		t.Errorf("another coach: %v", err)
	}
	if err := set(lukas, false); err != nil {
		t.Fatal(err)
	}
	if e, y := printed(lukas); e || y || group() {
		t.Errorf("taken off: %t %t", e, y)
	}
	for _, o := range overviews() {
		if strings.Contains(o, "–18|") || strings.Contains(o, "–24|") || strings.Contains(o, "Ziel") || strings.Contains(o, "erreicht") {
			t.Errorf("taken off the overviews: %s", o)
		}
	}
	if e, y := printed(self); e || y {
		t.Errorf("the student's own PDF follows: %t %t", e, y)
	}
	read := func(ctx context.Context) (*epochsv1.EpochReport, *epochsv1.YearReport) {
		t.Helper()
		e, err := s.report(ctx, nora, s.epoch(2))
		if err != nil {
			t.Fatal(err)
		}
		y, err := s.svc.GetYearReport(ctx, &epochsv1.GetYearReportRequest{StudentId: nora})
		if err != nil {
			t.Fatal(err)
		}
		return e, y.Report
	}
	if e, y := read(lukas); e.Target == nil || y.Target == nil || e.PrintTarget || y.PrintTarget || y.Epochs[1].Target != nil {
		t.Errorf("the screen of the team: %v %v", e.Target, y.Target)
	}
	if err := set(s.staff(authz.RoleSchoolAdmin), true); err != nil {
		t.Fatal(err)
	}
	if e, y := read(mirjam); e.Target != nil || y.Target != nil {
		t.Errorf("her mother reads the target: %v %v", e.Target, y.Target)
	}
	if e, y := printed(mirjam); e || y {
		t.Error("her mother's PDF has the target")
	}
	// A teacher whom a restriction names from a later day on: her own child, here as in the statistics.
	restriction := s.n(`WITH r AS (INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at)
		VALUES ($1::uuid, 'Petra Lang', $2::uuid, 'KESB 2027-1', daterange(($3::timestamptz)::date + 7, NULL), $3) RETURNING 1) SELECT count(*)::integer FROM r`, nora, s.user("Petra Lang"), s.clock.Now())
	if e, y := read(petra); restriction != 1 || e.Target != nil || y.Target != nil {
		t.Errorf("kept from her: %v %v", e.Target, y.Target)
	}
	if e, y := printed(petra); e || y {
		t.Error("the PDF for whom she is kept from has the target")
	}
	if n := s.n(`SELECT count(*) FROM admin_audit_log WHERE field = 'report_print_target'`); n != 2 {
		t.Errorf("%d audit rows", n)
	}
	if _, err := s.svc.SetReportTargetPrint(lukas, &epochsv1.SetReportTargetPrintRequest{IdempotencyKey: newKey(), StudentId: "x"}); says(err) != "InvalidArgument student_id" {
		t.Errorf("no student: %v", err)
	}
}

// UJ-02.S118 (#472): somebody of the staff who is the mother of a child reads no target of hers in the statistics either, the others' stay; and
// she is not among those named below the target.
func TestStatistics_ofTheOwnChild(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	petra := s.user("Petra Lang")
	read := func(whole bool) (*epochsv1.StatisticsRow, *epochsv1.StatisticsRow, *epochsv1.StatisticsSummary) {
		t.Helper()
		st := s.schoolStats(s.as(petra), &epochsv1.GetSchoolStatisticsRequest{EpochId: map[bool]string{false: s.epoch(2)}[whole], WholeYear: whole}).Statistics
		return rowOf(st, "Norah Keller"), rowOf(st, "Jonas Flury"), st.Summary
	}
	if n, _, sum := read(false); n.Target == nil || !slices.Contains(sum.BelowTarget, "Norah Keller") {
		t.Fatalf("a teacher reads the target of a child that is not hers: %v %v", n, sum)
	}
	s.exec(`UPDATE student_guardians SET guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid) WHERE student_id = $1::uuid AND guardian_id = (
		SELECT sg.guardian_id FROM student_guardians sg WHERE sg.student_id = $1::uuid AND NOT sg.info_only ORDER BY sg.guardian_id LIMIT 1)`, nora, s.asGuardian(petra))
	for _, whole := range []bool{false, true} {
		n, j, sum := read(whole)
		if n.Target != nil || j.Target == nil || slices.Contains(sum.BelowTarget, "Norah Keller") {
			t.Errorf("whole year %t: %v %v %v", whole, n.Target, j.Target, sum.BelowTarget)
		}
		for _, e := range n.Epochs {
			if e.Target != nil {
				t.Errorf("Epoch %d: %v", e.Number, e.Target)
			}
		}
	}
}

// asGuardian gives a member of the staff an entry among the guardians and returns her account.
func (s *site) asGuardian(user string) string {
	s.t.Helper()
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, '2026-08-01', '2026-08-01')`, user)
	return user
}
