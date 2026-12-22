package reports_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func (s *site) year(ctx context.Context, student, year string) (*epochsv1.YearReport, error) {
	r, err := s.svc.GetYearReport(ctx, &epochsv1.GetYearReportRequest{StudentId: student, YearId: year})
	return r.GetReport(), err
}

func (s *site) mustYear(student string) *epochsv1.YearReport {
	s.t.Helper()
	r, err := s.year(s.staff(authz.RoleSchoolAdmin), student, "")
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

func states(r *epochsv1.YearReport) string {
	var out []string
	for _, e := range r.Epochs {
		out = append(out, strings.TrimPrefix(e.State.String(), "REPORT_STATE_"))
	}
	return strings.Join(out, " ")
}

func target(t *epochsv1.ReportTarget) string {
	if t == nil {
		return "none"
	}
	return fmt.Sprintf("%d-%d %s %d", t.MinTenths, t.MaxTenths, strings.TrimPrefix(t.Standing.String(), "TARGET_STANDING_"), t.MissingTenths)
}

// UJ-02.S12: the sums of the year are the sums of its epochs. By hand: Epoch 1 with 22 of 22 WS and 2 modules, Epoch 2 with 19 of 20.5 WS and
// 13 of 14, Epoch 3 with an upgrade of 10, an attended one of 12 and a missing work of 3 WS: 22 of 25 and 2 of 3, Epochs 4 and 5 with 24 of
// 24 and 21 of 21. Together 112.5 WS, 108 WS completed, 96 %; the average is 108 / 5 = 21.6, below 22 by 0.4 WS.
func TestTheYearIsTheSumOfItsEpochs(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	s.take(nora, 1, mod{"A1", "Deutsch", "", 200}, done)
	s.take(nora, 1, mod{"B1", "Deutsch", "", 20}, done)
	s.take(nora, 3, mod{"A3", "Deutsch", "", 100}, upgraded)
	s.take(nora, 3, mod{"B3", "Mathematik", "", 120}, attended)
	s.take(nora, 3, mod{"C3", "Mathematik", "", 30}, missing)
	s.take(nora, 4, mod{"A4", "Deutsch", "", 240}, done)
	s.take(nora, 5, mod{"A5", "Deutsch", "", 210}, done)
	s.at(2027, 7, 5)
	r := s.mustYear(nora)
	if !r.Complete || states(r) != "ENDED ENDED ENDED ENDED ENDED" {
		t.Fatalf("complete %v, %s", r.Complete, states(r))
	}
	want := []string{"220/220/0/0 2/2/0/0 100% ws", "205/190/0/15 14/13/0/1 93% ws", "250/220/0/30 3/2/0/1 88% ws", "240/240/0/0 1/1/0/0 100% ws", "210/210/0/0 1/1/0/0 100% ws"}
	for i, e := range r.Epochs {
		if figures(e.Figures) != want[i] {
			t.Errorf("Epoch %d: %s", i+1, figures(e.Figures))
		}
	}
	if figures(r.Figures) != "1125/1080/0/45 21/19/0/2 96% ws" || r.AverageTenths != 216 || target(r.Target) != "220-240 UNDER 4" {
		t.Errorf("year %s, average %d, %s", figures(r.Figures), r.AverageTenths, target(r.Target))
	}
	if by := subjects(r.Subjects); !strings.HasPrefix(by, "Deutsch 785/800, Mathematik 145/175, ") {
		t.Errorf("subjects %s", by)
	}
	if len(r.Epochs[1].Modules) != 14 || len(r.Epochs[1].Uncounted) != 1 || r.ClassName != "OS 7/8" || r.CoachName != "Lukas Meier" {
		t.Errorf("the modules of Epoch 2: %d, %v", len(r.Epochs[1].Modules), r.Epochs[1].Uncounted)
	}
}

// While the year runs only the epochs that have started are in the sums, only those that are over in the average; a planned one is listed.
func TestARunningYear(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.take(nora, 1, mod{"A1", "", "", 230}, done)
	s.take(nora, 2, mod{"A2", "", "", 100}, done)
	s.take(nora, 2, mod{"B2", "", "", 50}, open)
	s.take(nora, 3, mod{"A3", "", "", 220}, open)
	s.at(2026, 12, 16)
	r := s.mustYear(nora)
	if r.Complete || states(r) != "ENDED RUNNING PLANNED EMPTY EMPTY" || figures(r.Figures) != "380/330/50/0 3/2/1/0 87% ws" ||
		r.AverageTenths != 230 || target(r.Target) != "220-240 REACHED 0" || r.AsOf.Day != 16 {
		t.Errorf("%v %s: %s, average %d, %s", r.Complete, states(r), figures(r.Figures), r.AverageTenths, target(r.Target))
	}
	if r.Epochs[2].Figures.EnrolledTenths != 220 || len(r.Epochs[2].Modules) != 1 {
		t.Errorf("the planned epoch: %v", r.Epochs[2].Figures)
	}
	// In the first epoch nothing is over yet: no average, and the target is not judged.
	s.at(2026, 9, 1)
	if r := s.mustYear(nora); r.AverageTenths != 0 || target(r.Target) != "220-240 OPEN 0" || figures(r.Figures) != "230/230/0/0 1/1/0/0 100% ws" {
		t.Errorf("in Epoch 1: %d, %s, %s", r.AverageTenths, target(r.Target), figures(r.Figures))
	}
}

// A student who changed her level in the year: the epochs on the feedback level have no report and are in no sum; the average compares each
// epoch with its own target. By hand: Epoch 1 with 15 of 16 WS against 16–18, Epoch 4 with 23 of 23 against 22–24: 38 / 2 = 19 WS against
// 19–21, so on target; 38 of 39 WS are 97 %.
func TestAChangeOfLevelInTheYear(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael Wyss")
	s.evaluate("Primarschule", "FEEDBACK")
	s.take(mael, 1, mod{"A1", "", "", 150}, done)
	s.take(mael, 1, mod{"B1", "", "", 10}, notDone)
	s.exec(`UPDATE epoch_plans SET target_min_ws = 16, target_max_ws = 18 WHERE student_id = $1::uuid`, mael)
	s.take(mael, 2, mod{"A2", "", "", 200}, open)
	s.take(mael, 3, mod{"A3", "", "", 200}, open)
	s.take(mael, 4, mod{"A4", "", "", 230}, done)
	const low = 5
	class := s.id(`SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid`, mael)
	s.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid`, mael)
	for _, x := range []struct {
		grade    int
		from, to string
	}{{10, "2026-08-17", "2026-11-01"}, {low, "2026-11-01", "2027-02-22"}, {10, "2027-02-22", "2027-07-03"}} {
		s.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period) VALUES ($1::uuid, $2::uuid, $3, daterange($4::date, $5::date))`, mael, class, x.grade, x.from, x.to)
	}
	s.at(2027, 4, 26)
	r := s.mustYear(mael)
	has := ""
	for _, e := range r.Epochs {
		has += map[bool]string{true: "x", false: "-"}[e.HasReport]
	}
	if has != "x--xx" || r.Epochs[1].Figures != nil || len(r.Epochs[1].Modules) != 0 {
		t.Fatalf("the epochs with a report: %s, Epoch 2 %v", has, r.Epochs[1])
	}
	if figures(r.Figures) != "390/380/0/10 3/2/0/1 97% ws" || r.AverageTenths != 190 || target(r.Target) != "190-210 REACHED 0" {
		t.Errorf("year %s, average %d, %s", figures(r.Figures), r.AverageTenths, target(r.Target))
	}
	// On a feedback level in every epoch there is no report.
	s.exec(`UPDATE student_enrollments SET grade = $2 WHERE student_id = $1::uuid`, mael, low)
	if _, err := s.year(s.staff(authz.RoleSchoolAdmin), mael, ""); says(err) != "FailedPrecondition feedback_level" {
		t.Errorf("only feedback: %v", err)
	}
}

// UJ-15.S69: a year without weekly hours counts modules and has no target; with one epoch of hours the year counts hours, and only that epoch
// is in the average.
func TestAYearWithoutWeeklyHours(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael Wyss")
	for title, st := range map[string]string{"Kochen": done, "Tanzen": done, "Wald": done, "Malen": attended, "Werken": missing} {
		s.take(mael, 2, mod{title, "", "", 0}, st)
	}
	r := s.mustYear(mael)
	if figures(r.Figures) != "0/0/0/0 5/4/0/1 80% modules" || r.Target != nil || r.AverageTenths != 0 {
		t.Errorf("without hours: %s, %s", figures(r.Figures), target(r.Target))
	}
	s.take(mael, 1, mod{"Lesen", "", "", 240}, done)
	if r = s.mustYear(mael); figures(r.Figures) != "240/240/0/0 6/5/0/1 100% ws" || r.AverageTenths != 240 || target(r.Target) != "220-240 REACHED 0" {
		t.Errorf("with one epoch of hours: %s, average %d, %s", figures(r.Figures), r.AverageTenths, target(r.Target))
	}
}

// UJ-02.E10: the readers of the year report are those of the epoch report.
func TestWhoReadsTheYear(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	jonas := s.account(s.student("Jonas Flury"))
	if _, err := s.year(s.as(s.user("Simon Hunziker")), nora, ""); err != nil {
		t.Errorf("a teacher: %v", err)
	}
	for _, c := range []struct {
		ctx           context.Context
		student, year string
		want          string
	}{
		{jonas, nora, "", "PermissionDenied student"}, {s.staff(authz.RoleSecretary), nora, "", "PermissionDenied permission denied"},
		{s.account(nora), "", "x", "InvalidArgument year_id"}, {s.account(nora), "", newKey(), "NotFound year"}, {context.Background(), nora, "", "Unauthenticated no session"},
	} {
		if _, err := s.year(c.ctx, c.student, c.year); says(err) != c.want {
			t.Errorf("%q, want %q", says(err), c.want)
		}
	}
}

// stay sets the days a student is enrolled at the school, both included.
func (s *site) stay(student, first, last string) {
	s.t.Helper()
	s.exec(`UPDATE student_enrollments SET active_period = daterange($2::date, $3::date, '[]') WHERE student_id = $1::uuid`, student, first, last)
}

func (s *site) reported(r *epochsv1.YearReport) string {
	out := ""
	for _, e := range r.Epochs {
		out += map[bool]string{true: "x", false: "-"}[e.HasReport]
	}
	return out
}

// A student who joined the school on 4 January has no report of the epochs before: she is in no statistics of them and not below a target
// there. By hand: Epoch 3 with 18 of 20 WS (2 modules, 1 completed), Epoch 4 with 24 of 24; 42 of 44 WS are 95 %, (18 + 24) / 2 = 21 WS on
// average against 22-24, so 1 WS below.
func TestAStudentWhoJoinedLate(t *testing.T) {
	s := newSite(t)
	nora, _, _, _ := s.lukasGroup()
	elin := s.student("Elin Bucher")
	lukas := s.as(s.user("Lukas Meier"))
	before := s.coachStats(lukas, &epochsv1.GetCoachStatisticsRequest{EpochId: s.epoch(2)}).Statistics
	s.stay(elin, "2027-01-04", "2027-07-02")
	s.take(elin, 3, mod{"A3", "", "", 180}, done)
	s.take(elin, 3, mod{"B3", "", "", 20}, notDone)
	s.take(elin, 4, mod{"A4", "", "", 240}, done)
	s.at(2027, 4, 26)
	r := s.mustYear(elin)
	if s.reported(r) != "--xxx" || figures(r.Figures) != "440/420/0/20 3/2/0/1 95% ws" || r.AverageTenths != 210 || target(r.Target) != "220-240 UNDER 10" {
		t.Errorf("%s, %s, average %d, %s", s.reported(r), figures(r.Figures), r.AverageTenths, target(r.Target))
	}
	if _, err := s.report(lukas, elin, s.epoch(2)); says(err) != "FailedPrecondition not_enrolled" {
		t.Errorf("Epoch 2: %v", err)
	}
	// Without her the averages of Epoch 2 run over seven students with hours instead of eight: (19 + 22) / 7 = 5.9 WS.
	st := s.coachStats(lukas, &epochsv1.GetCoachStatisticsRequest{EpochId: s.epoch(2)}).Statistics
	if rowOf(before, "Elin Bucher") == nil || rowOf(st, "Elin Bucher") != nil || st.Summary.WithHours != 7 || st.Summary.AverageCompletedTenths != 59 ||
		slices.Contains(st.Summary.BelowTarget, "Elin Bucher") || len(st.Feedback) != 1 {
		t.Errorf("the coach's Epoch 2: %v", st.Summary)
	}
	if y := rowOf(s.coachStats(lukas, &epochsv1.GetCoachStatisticsRequest{WholeYear: true}).Statistics, "Elin Bucher"); figures(y.Figures) != figures(r.Figures) || y.AverageCompletedTenths != 210 {
		t.Errorf("the coach's year: %s", figures(y.Figures))
	}
	if got := s.must(nora, 2); figures(got.Figures) != "205/190/0/15 14/13/0/1 93% ws" {
		t.Errorf("Norah: %s", figures(got.Figures))
	}
}

// A student who left on 27 November, in Epoch 2. By hand: Epoch 1 with 22 of 22 WS; Epoch 2 with 10 of 10 WS and a module of 5 WS withdrawn;
// 32 of 32 WS, (22 + 10) / 2 = 16 WS on average, 6 below 22. The epochs after it have no report and are in no average.
func TestAStudentWhoLeftEarly(t *testing.T) {
	s := newSite(t)
	finn := s.student("Finn Gerber")
	s.take(finn, 1, mod{"A1", "", "", 220}, done)
	s.take(finn, 2, mod{"A2", "", "", 100}, done)
	gone := s.take(finn, 2, mod{"B2", "", "", 50}, open)
	s.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'WITHDRAWN', cancelled_at = $2 WHERE enrolment_id = $1::uuid`, gone, s.clock.Now())
	s.stay(finn, "2026-08-17", "2026-11-27")
	s.at(2027, 4, 26)
	r := s.mustYear(finn)
	if s.reported(r) != "xx---" || figures(r.Figures) != "320/320/0/0 2/2/0/0 100% ws" || r.AverageTenths != 160 || target(r.Target) != "220-240 UNDER 60" || r.ClassName == "" ||
		len(r.Epochs[1].Uncounted) != 1 {
		t.Errorf("%s, %s, average %d, %s, class %q", s.reported(r), figures(r.Figures), r.AverageTenths, target(r.Target), r.ClassName)
	}
	if st := s.coachStats(s.as(s.user("Lukas Meier")), &epochsv1.GetCoachStatisticsRequest{EpochId: s.epoch(3)}).Statistics; rowOf(st, "Finn Gerber") != nil {
		t.Error("he is no coachee any more")
	}
	// Nobody who never was at the school has a year, and the school admin reads it like that.
	s.exec(`DELETE FROM epoch_plans WHERE student_id = $1::uuid`, finn)
	s.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid`, finn)
	for _, err := range []error{second(s.year(s.staff(authz.RoleSchoolAdmin), finn, "")), second(s.report(s.staff(authz.RoleSchoolAdmin), finn, ""))} {
		if says(err) != "FailedPrecondition not_enrolled" {
			t.Errorf("never enrolled: %v", err)
		}
	}
}

func second[T any](_ T, err error) error { return err }
