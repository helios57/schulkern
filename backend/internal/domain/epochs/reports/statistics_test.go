package reports_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/reports"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func (s *site) coachStats(ctx context.Context, req *epochsv1.GetCoachStatisticsRequest) *epochsv1.GetCoachStatisticsResponse {
	s.t.Helper()
	r, err := s.svc.GetCoachStatistics(ctx, req)
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

func rowOf(s *epochsv1.Statistics, name string) *epochsv1.StatisticsRow {
	i := slices.IndexFunc(s.Rows, func(r *epochsv1.StatisticsRow) bool { return r.Name == name })
	if i < 0 {
		return nil
	}
	return s.Rows[i]
}

// lukasGroup are the coachees of Lukas Meier with Epoch 2 over: Norah (20.5 / 19 WS, 1 of 14 not completed), Jonas (22 / 22), Mael on a level
// with completion sheets but without hours (4 of 5 modules), Leo on a feedback level with 3 offerings, 2 of them with sentences; the others
// hold nothing.
func (s *site) lukasGroup() (nora, jonas, mael, leo string) {
	s.t.Helper()
	nora, jonas, mael, leo = s.student("Norah Keller"), s.student("Jonas Flury"), s.student("Mael Wyss"), s.student("Leo Keller")
	s.norasEpoch2(nora)
	s.take(jonas, 2, mod{"Projekt", "", "", 220}, done)
	for title, st := range map[string]string{"Kochen": done, "Tanzen": done, "Wald": done, "Malen": attended, "Werken": missing} {
		s.take(mael, 2, mod{title, "", "", 0}, st)
	}
	s.level(leo, "Kindergarten")
	s.evaluate("Kindergarten", "FEEDBACK")
	for i, title := range []string{"Singen", "Turnen", "Basteln"} {
		en := s.take(leo, 2, mod{title, "", "", 10}, open)
		if i < 2 {
			s.exec(`INSERT INTO offering_feedback_entries (enrolment_id, text, updated_at) VALUES ($1::uuid, 'Er war dabei.', $2)`, en, s.clock.Now())
		}
	}
	s.take(leo, 2, mod{"Lernzeit", "", "STUDY_TIME", 0}, open)
	return nora, jonas, mael, leo
}

// UJ-16.S15, S77: one row per coachee with the figures of her own report, those with feedback apart. By hand: nine of ten coachees have a
// report, Mael's counts modules, so eight have hours: (19 + 22) / 8 = 5.125, so 5.1 WS completed and (20.5 + 22) / 8 = 5.3 enrolled; all but
// Jonas are below their target; two students have modules not completed.
func TestCoachStatisticsOfAnEpoch(t *testing.T) {
	s := newSite(t)
	nora, _, _, _ := s.lukasGroup()
	r := s.coachStats(s.as(s.user("Lukas Meier")), &epochsv1.GetCoachStatisticsRequest{})
	st := r.Statistics
	if r.Coach.Name != "Lukas Meier" || !r.Coach.Own || r.Coach.Coachees != 10 || len(r.Coaches) != 1 || r.Period.EpochId != s.epoch(2) || len(r.Period.Epochs) != 5 ||
		st.State != epochsv1.ReportState_REPORT_STATE_ENDED {
		t.Fatalf("coach %v, period %v, %v", r.Coach, r.Period.EpochId, st.State)
	}
	if len(st.Rows) != 9 || len(st.Feedback) != 1 {
		t.Fatalf("%d rows and %d with feedback", len(st.Rows), len(st.Feedback))
	}
	n := rowOf(st, "Norah Keller")
	own := s.must(nora, 2)
	if figures(n.Figures) != "205/190/0/15 14/13/0/1 93% ws" || figures(n.Figures) != figures(own.Figures) || target(n.Target) != target(own.Target) || n.ClassName != "OS 7/8" {
		t.Errorf("Norah: %s, %s, her report %s", figures(n.Figures), target(n.Target), figures(own.Figures))
	}
	if m := rowOf(st, "Mael Wyss"); figures(m.Figures) != "0/0/0/0 5/4/0/1 80% modules" || m.Target != nil {
		t.Errorf("Mael: %s", figures(m.Figures))
	}
	if f := st.Feedback[0]; f.Name != "Leo Keller" || f.Offerings != 3 || f.Written != 2 {
		t.Errorf("Leo: %v", f)
	}
	sum := st.Summary
	if sum.Students != 9 || sum.WithHours != 8 || sum.AverageCompletedTenths != 51 || sum.AverageEnrolledTenths != 53 || sum.Judged != 8 || len(sum.BelowTarget) != 7 ||
		slices.Contains(sum.BelowTarget, "Jonas Flury") || !slices.Contains(sum.BelowTarget, "Norah Keller") || sum.NotCompletedModules != 2 || sum.NotCompletedStudents != 2 {
		t.Errorf("summary %v", sum)
	}
	// While the epoch runs nobody is below the target yet, and an open completion is counted.
	s.exec(`DELETE FROM module_completions mc USING enrolments en JOIN epoch_plans pl USING (plan_id) WHERE mc.enrolment_id = en.enrolment_id AND pl.student_id = $1::uuid`, s.student("Jonas Flury"))
	s.at(2026, 12, 16)
	if sum := s.coachStats(s.as(s.user("Lukas Meier")), &epochsv1.GetCoachStatisticsRequest{EpochId: s.epoch(2)}).Statistics.Summary; sum.Judged != 0 || len(sum.BelowTarget) != 0 || sum.OpenModules != 1 {
		t.Errorf("in the closing week: %v", sum)
	}
}

// UJ-16.S19: the school year sums the epochs that have started, and the average is per epoch that is over: Norah 20 + 19 WS of two epochs is 19.5.
func TestCoachStatisticsOfAYear(t *testing.T) {
	s := newSite(t)
	nora, _, _, leo := s.lukasGroup()
	s.take(nora, 1, mod{"A1", "", "", 200}, done)
	s.take(nora, 3, mod{"A3", "", "", 220}, open)
	s.take(leo, 1, mod{"Malen", "", "", 10}, open)
	lukas := s.as(s.user("Lukas Meier"))
	st := s.coachStats(lukas, &epochsv1.GetCoachStatisticsRequest{WholeYear: true}).Statistics
	n := rowOf(st, "Norah Keller")
	if st.State != epochsv1.ReportState_REPORT_STATE_RUNNING || figures(n.Figures) != "405/390/0/15 15/14/0/1 96% ws" || n.AverageCompletedTenths != 195 || n.AverageEnrolledTenths != 203 ||
		target(n.Target) != "220-240 UNDER 25" || len(n.Epochs) != 5 || n.Epochs[2].Figures.EnrolledTenths != 220 {
		t.Errorf("Norah's year: %s, average %d of %d, %s", figures(n.Figures), n.AverageCompletedTenths, n.AverageEnrolledTenths, target(n.Target))
	}
	if own := s.mustYear(nora); own.AverageTenths != n.AverageCompletedTenths || figures(own.Figures) != figures(n.Figures) {
		t.Errorf("her own year: %s", figures(own.Figures))
	}
	if f := st.Feedback[0]; f.Offerings != 4 || f.Written != 2 {
		t.Errorf("Leo's year: %v", f)
	}
	s.at(2027, 7, 5)
	if st := s.coachStats(lukas, &epochsv1.GetCoachStatisticsRequest{WholeYear: true}).Statistics; st.State != epochsv1.ReportState_REPORT_STATE_ENDED {
		t.Errorf("after Epoch 5: %v", st.State)
	}
}

// UJ-16.S20, S76 (PROFILES §3): a coach reads her own coachees, the deputy during her period also the coach's, the school admin any coach's;
// another teacher, the secretary and the family are denied.
func TestWhoReadsCoachStatistics(t *testing.T) {
	s := newSite(t)
	s.lukasGroup()
	lukas, petra := s.user("Lukas Meier"), s.user("Petra Lang")
	ask := func(ctx context.Context, coach string) (*epochsv1.GetCoachStatisticsResponse, error) {
		return s.svc.GetCoachStatistics(ctx, &epochsv1.GetCoachStatisticsRequest{CoachUserId: coach})
	}
	if _, err := ask(s.as(petra), lukas); says(err) != "PermissionDenied coach" {
		t.Errorf("another teacher: %v", err)
	}
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2026-12-14,2027-01-09)', $3)`, lukas, petra, s.clock.Now())
	r, err := ask(s.as(petra), lukas)
	if err != nil || r.Coach.Name != "Lukas Meier" || len(r.Statistics.Rows) != 9 || len(r.Coaches) != 2 || !r.Coaches[0].Own || r.Coaches[1].DeputyUntil.GetDay() != 8 {
		t.Fatalf("the deputy: %v %v", r.GetCoaches(), err)
	}
	if own, err := ask(s.as(petra), ""); err != nil || own.Coach.Name != "Petra Lang" {
		t.Errorf("her own first: %v", err)
	}
	s.at(2027, 1, 8)
	if _, err := ask(s.as(petra), lukas); err != nil {
		t.Errorf("on the last day: %v", err)
	}
	s.at(2027, 1, 9)
	if _, err := ask(s.as(petra), lukas); says(err) != "PermissionDenied coach" {
		t.Errorf("after her period: %v", err)
	}
	admin := s.staff(authz.RoleSchoolAdmin)
	if r, err := ask(admin, petra); err != nil || r.Coach.Name != "Petra Lang" || len(r.Coaches) < 5 {
		t.Errorf("the school admin: %v", err)
	}
	if r, err := ask(admin, ""); err != nil || r.Coach == nil || r.Coach.Own {
		t.Errorf("the school admin without coachees gets the first coach: %v %v", r.GetCoach(), err)
	}
	for who, c := range map[string]struct {
		ctx  context.Context
		want string
	}{
		"the secretary": {s.staff(authz.RoleSecretary), "PermissionDenied permission denied"}, "a guardian": {s.guardian(s.student("Leo Keller"), false), "PermissionDenied permission denied"},
		"nobody": {context.Background(), "Unauthenticated no session"},
	} {
		if _, err := ask(c.ctx, lukas); says(err) != c.want {
			t.Errorf("%s: %v", who, err)
		}
	}
	for want, req := range map[string]*epochsv1.GetCoachStatisticsRequest{
		"InvalidArgument coach_user_id": {CoachUserId: "x"}, "InvalidArgument epoch_id": {EpochId: "x"}, "NotFound epoch": {EpochId: newKey()},
		"InvalidArgument year_id": {WholeYear: true, YearId: "x"}, "NotFound year": {WholeYear: true, YearId: newKey()}, "PermissionDenied coach": {CoachUserId: newKey()},
	} {
		if _, err := s.svc.GetCoachStatistics(admin, req); says(err) != want {
			t.Errorf("%q, want %q", says(err), want)
		}
	}
}

// counting counts the queries of a service.
type counting struct {
	catalog.DB
	n atomic.Int64
}

func (c *counting) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.n.Add(1)
	return c.DB.Query(ctx, sql, args...)
}

func (c *counting) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.n.Add(1)
	return c.DB.QueryRow(ctx, sql, args...)
}

// The number of queries does not grow with the students: a coach with two coachees (one with a plan, one without) asks as many as one with ten.
func TestQueriesDoNotGrow(t *testing.T) {
	s := newSite(t)
	s.lukasGroup()
	db := &counting{DB: s.pool}
	svc := reports.NewServiceOn(db, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	lukas := s.as(s.user("Lukas Meier"))
	ask := func() int64 {
		t.Helper()
		db.n.Store(0)
		for _, year := range []bool{false, true} {
			if _, err := svc.GetCoachStatistics(lukas, &epochsv1.GetCoachStatisticsRequest{WholeYear: year}); err != nil {
				t.Fatal(err)
			}
		}
		return db.n.Load()
	}
	ten := ask()
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE coach_user_id = $2::uuid AND student_id NOT IN ($3::uuid, $4::uuid)`, s.user("Petra Lang"), s.user("Lukas Meier"), s.student("Norah Keller"),
		s.student("Finn Gerber"))
	two := ask()
	if two != ten || ten == 0 {
		t.Errorf("%d queries for ten coachees, %d for two", ten, two)
	}
	if !strings.Contains(s.coachStats(lukas, &epochsv1.GetCoachStatisticsRequest{}).Statistics.Rows[1].Name, "Norah") {
		t.Error("two coachees are left")
	}
}

// In the summer the enrolments of the last school day count, and a deputy is judged on today: a period that ended with the school year
// gives nothing any more, one in the summer does.
func TestDeputyInTheSummer(t *testing.T) {
	s := newSite(t)
	s.lukasGroup()
	lukas, petra := s.user("Lukas Meier"), s.user("Petra Lang")
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2027-06-01,2027-07-03)', $3)`, lukas, petra, s.clock.Now())
	s.at(2027, 7, 5)
	ask := func() (*epochsv1.GetCoachStatisticsResponse, error) {
		return s.svc.GetCoachStatistics(s.as(petra), &epochsv1.GetCoachStatisticsRequest{CoachUserId: lukas})
	}
	if _, err := ask(); says(err) != "PermissionDenied coach" {
		t.Errorf("her period ended with the school year: %v", err)
	}
	s.exec(`UPDATE coach_deputies SET period = '[2027-07-05,2027-07-20)'`)
	if r, err := ask(); err != nil || r.Coach.GetName() != "Lukas Meier" || len(r.Statistics.Rows) == 0 || r.Coach.DeputyUntil.GetDay() != 19 {
		t.Errorf("she stands in during the summer: %v %v", r.GetCoach(), err)
	}
}

// On 5 July the enrolments have ended: the coach still reads the year of her coachees, and a guardian and a teacher the reports.
func TestStatisticsInTheSummer(t *testing.T) {
	s := newSite(t)
	nora, _, _, _ := s.lukasGroup()
	s.at(2027, 7, 5)
	r := s.coachStats(s.as(s.user("Lukas Meier")), &epochsv1.GetCoachStatisticsRequest{WholeYear: true})
	if r.Coach.GetCoachees() != 10 || len(r.Statistics.Rows) != 9 || rowOf(r.Statistics, "Norah Keller").ClassName != "OS 7/8" || r.Period.YearFirst.Year != 2026 {
		t.Errorf("%d coachees, %d rows", r.Coach.GetCoachees(), len(r.Statistics.Rows))
	}
	for who, ctx := range map[string]context.Context{"her mother": s.guardian(nora, false), "a teacher": s.as(s.user("Simon Hunziker")), "Norah": s.account(nora)} {
		if y, err := s.year(ctx, nora, ""); err != nil || !y.Complete || figures(y.Figures) != "205/190/0/15 14/13/0/1 93% ws" {
			t.Errorf("%s: %v", who, err)
		}
	}
}
