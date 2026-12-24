package absences_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	"github.com/helios57/schulkern/backend/internal/domain/absences"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// recorded runs what follows a restriction that names Reto for Mael on the days, as people does when Karin records it.
func (s *school) recorded(days people.Days) {
	s.t.Helper()
	karinID, retoID := s.one(`SELECT user_id::text FROM users WHERE email = $1`, karin), s.one(`SELECT user_id::text FROM users WHERE email = $1`, reto)
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		return s.svc.PickupRestricted(context.Background(), tx, s.clock.Now(), people.Actor{UserID: karinID, Roles: authz.RoleSchoolAdmin}, s.mael, retoID, days)
	}); err != nil {
		s.t.Fatal(err)
	}
}

// REQ-CUST-SAFE-012: what a guardian reported for today and later waits for a call once a restriction names him. The child is expected again, the days
// that are over stay, he reads his report as he sent it, and what the office confirms counts, also when the restriction changes later.
func TestPickupRestricted_whatHeReportedWaits(t *testing.T) {
	s := newSchool(t) // Tuesday 2026-11-17, 07:15
	s.hooks.AddSource(absences.Source())
	s.mustReport(sandra, s.mael, days(date(2026, 11, 26), date(2026, 11, 26), whole))
	s.clock.Set(at(2026, 11, 16, 7, 0))
	s.mustReport(reto, s.mael, days(date(2026, 11, 16), date(2026, 11, 19), whole))
	s.clock.Set(at(2026, 11, 17, 7, 15))
	before := s.family(reto).Absences
	s.exec(`DELETE FROM notifications`)
	s.facts = nil
	s.restrict(reto)
	s.recorded(people.Days{From: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)})

	expected := func(day int) bool {
		t.Helper()
		d, err := s.hooks.On(context.Background(), s.pool, time.Date(2026, 11, day, 0, 0, 0, 0, time.UTC), []string{s.mael})
		if err != nil {
			t.Fatal(err)
		}
		return d[s.mael].Morning.Expected()
	}
	if expected(16) || !expected(17) || !expected(19) || expected(26) {
		t.Errorf("expected on the 16th %t, 17th %t, 19th %t, 26th %t", expected(16), expected(17), expected(19), expected(26))
	}
	if f := s.lastFact(); len(f.Days) != 3 || s.told(absences.KindRestrictedReported) != "Andrea,Karin" {
		t.Errorf("%d days are free again, told %q", len(f.Days), s.told(absences.KindRestrictedReported))
	}
	after := s.family(reto).Absences
	if len(before) != 2 || len(after) != 1 || after[0].State != absencesv1.AbsenceState_ABSENCE_STATE_SENT || after[0].LastDay.Day != 19 {
		t.Errorf("he read %v and reads %v", before, after)
	}
	if n := s.one(`SELECT count(*)::text FROM notifications n JOIN users u USING (user_id) WHERE u.email = $1`, reto); n != "0" {
		t.Errorf("he got %s notices", n)
	}
	s.decide(andrea, true, "Gesprochen mit Sandra Wyss")
	if expected(17) || expected(19) {
		t.Error("the confirmed days do not count")
	}
	// The dates of the restriction change: what was confirmed on a call stays, and nothing waits twice.
	s.recorded(people.Days{From: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC), To: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)})
	if open := s.open(andrea); len(open) != 0 || expected(18) {
		t.Errorf("after another change %d requests wait", len(open))
	}
	if again := s.family(reto).Absences; len(again) != 1 {
		t.Errorf("he reads %v", again)
	}
	if err := s.svc.RightsChanged(context.Background(), nil, s.clock.Now(), people.RightsChange{}); err != nil {
		t.Error(err)
	}
}

// AGENTS §5: whoever works at the school reads about her own child what she reads as a guardian: that the child is away, but neither why nor the note
// when the other guardian reported it, in no list, no request, no answer. A guardian without custody does not find the child at all.
func TestOwnChild_ofSomebodyOfTheStaff(t *testing.T) {
	s := newSchool(t) // Tuesday 2026-11-17, 07:15
	s.hooks.AddSource(absences.Source())
	today := days(date(2026, 11, 17), date(2026, 11, 17), whole)
	if _, err := s.report(sandra, s.mael, today, "Fieber seit gestern", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.report(sandra, s.mael, days(date(2026, 11, 12), date(2026, 11, 12), whole), "Bauchweh", true); err != nil {
		t.Fatal(err)
	}
	roles := func(r authz.Role) {
		s.exec(`UPDATE users SET roles = $2 WHERE email = $1`, reto, int32(r|authz.RoleGuardian))
	}
	for _, r := range []authz.Role{authz.RoleTeacher, authz.RoleSecretary, authz.RoleSchoolAdmin} {
		roles(r)
		list := s.list(reto, nil).Absences
		if len(list) != 1 || list[0].StudentId != s.mael || list[0].Category != nil || list[0].Note != "" || list[0].DecisionReason != "" {
			t.Errorf("role %d reads %v", r, list)
		}
		if r == authz.RoleTeacher {
			continue
		}
		open := s.open(reto)
		if len(open) != 1 || open[0].StudentId != s.mael || strings.Contains(open[0].String(), "Bauchweh") || strings.Contains(open[0].String(), "ILLNESS") {
			t.Errorf("role %d reads the request %v", r, open)
		}
		if got := s.open(andrea); len(got) != 1 || !strings.Contains(got[0].String(), "Bauchweh") {
			t.Errorf("the secretary reads %v", got)
		}
	}
	// What a command of the office answers with says no more.
	res, err := s.cancel(reto, s.list(reto, nil).Absences[0].Id, s.list(reto, nil).Absences[0].Version, "")
	if err != nil || strings.Contains(res.String(), "Fieber") {
		t.Errorf("the answer: %v, %v", res, err)
	}
	if _, err := s.report(sandra, s.mael, days(date(2026, 11, 17), date(2026, 11, 18), whole), "Fieber seit gestern", false); err != nil {
		t.Fatal(err)
	}
	a := s.list(reto, nil).Absences[0]
	shorter, err := s.change(reto, &absencesv1.ChangeAbsenceRequest{AbsenceId: a.Id, Version: a.Version, BackDay: date(2026, 11, 18)})
	if err != nil || len(shorter.Absences) != 1 || shorter.Absences[0].Category != nil || strings.Contains(shorter.String(), "Fieber") {
		t.Errorf("the answer to a change: %v, %v", shorter, err)
	}
	// Decided by the admin himself: the answer and the list of what is decided hold neither.
	s.decide(reto, true, "Mit Sandra telefoniert: Bauchweh")
	decided, err := s.requests.ListOverrideRequests(s.as(reto), &corev1.ListOverrideRequestsRequest{Decided: true})
	if err != nil || len(decided.Requests) != 1 || strings.Contains(decided.String(), "Bauchweh") {
		t.Errorf("decided: %v, %v", decided, err)
	}
	// What he says himself he reads.
	s.exec(`DELETE FROM absences`)
	if _, err := s.report(reto, s.mael, today, "Zahnarzt", false); err != nil {
		t.Fatal(err)
	}
	if list := s.list(reto, nil).Absences; len(list) != 1 || list[0].Note != "Zahnarzt" {
		t.Errorf("his own report: %v", list)
	}
	s.exec(`UPDATE student_guardians SET custody = false WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2)`, s.mael, reto)
	roles(authz.RoleTeacher)
	if list := s.list(reto, nil).Absences; len(list) != 0 {
		t.Errorf("without custody he reads %v", list)
	}
	if list := s.list(andrea, nil).Absences; len(list) != 1 {
		t.Errorf("the secretary reads %v", list)
	}
}

// UJ-03.S73: a guardian does not change what she said about a day that is over; the office does about its own report.
func TestChange_whyOfADayThatIsOver(t *testing.T) {
	s := newSchool(t)
	a := s.mustReport(mirjam, s.leo, days(date(2026, 11, 17), date(2026, 11, 17), whole))
	s.clock.Set(at(2026, 11, 18, 8, 0))
	note := "doch gesund"
	for _, req := range []*absencesv1.ChangeAbsenceRequest{{Note: &note}, {CategoryId: s.category("FAMILY")}} {
		req.AbsenceId, req.Version = a.Id, a.Version
		_, err := s.change(mirjam, req)
		want(t, "after the day", err, codes.FailedPrecondition, "day_past")
	}
	if n := s.one(`SELECT count(*)::text FROM absences WHERE note IS NOT NULL OR row_version > 1`); n != "0" {
		t.Error("it is changed all the same")
	}
}

// A year that moves takes the calendar first and then the rows of the features; a report takes them in the same order, so neither waits for the other
// for ever.
func TestReport_whileTheYearMoves(t *testing.T) {
	s, ctx := newSchool(t), context.Background()
	usages := &settings.Usages{}
	usages.AddCalendar(s.svc)
	school := settingsrpc.NewService(s.pool, s.clock, quiet(), "").WithUsages(usages)
	reached, goOn := make(chan struct{}), make(chan struct{})
	// The lunch follows a report within its transaction: it holds its settings.
	const lunch = `SELECT 1 FROM meal_settings FOR UPDATE`
	s.inside = func(tx pgx.Tx) error {
		s.inside = nil
		close(reached)
		<-goOn
		_, err := tx.Exec(ctx, lunch)
		return err
	}
	reported, moved := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := s.report(reto, s.mael, days(date(2026, 11, 26), date(2026, 11, 27), whole), "", false)
		reported <- err
	}()
	<-reached
	go func() {
		moved <- pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			p, _ := session.PrincipalFrom(s.as(karin))
			return school.ChangeCalendar(ctx, tx, p, s.clock.Now(), func() error {
				if _, err := tx.Exec(ctx, lunch); err != nil { // as the settings of the lunch move with the year
					return err
				}
				_, err := tx.Exec(ctx, bridge)
				return err
			})
		})
	}()
	s.waits()
	close(goOn)
	if err := errors.Join(<-reported, <-moved); err != nil {
		t.Fatal(err)
	}
}

// UJ-03.E73: a restriction that begins later holds from today on for what he reports, reads and hears, and what he reported before it waits.
func TestRestricted_fromALaterDayOn(t *testing.T) {
	s := newSchool(t) // Tuesday 2026-11-17
	s.mustReport(sandra, s.mael, days(date(2026, 11, 19), date(2026, 11, 19), whole))
	s.mustReport(reto, s.mael, days(date(2026, 11, 20), date(2026, 11, 20), whole))
	s.exec(`DELETE FROM notifications`)
	s.exec(`DELETE FROM domain_events`)
	s.restrict(reto)
	s.exec(`UPDATE pickup_restrictions SET valid_period = '[2026-12-07,)'`)
	s.recorded(people.Days{From: day(2026, 12, 7)})
	page := s.family(reto)
	if len(page.Absences) != 1 || page.Absences[0].State != absencesv1.AbsenceState_ABSENCE_STATE_SENT {
		t.Errorf("his page: %v", page.Absences)
	}
	if n := s.one(`SELECT count(*)::text FROM override_requests WHERE status = 'PENDING'`); n != "1" {
		t.Errorf("%s reports wait, want the one from before", n)
	}
	if pre, err := s.preview(reto, s.mael, days(date(2026, 11, 24), date(2026, 11, 24), whole)); err != nil || !pre.WithSchool || len(pre.Days)+len(pre.Informed) != 0 {
		t.Errorf("the preview: %v, %v", pre, err)
	}
	if res, err := s.report(reto, s.mael, days(date(2026, 11, 24), date(2026, 11, 24), whole), "", false); err != nil || res.Absence != nil || res.Request == nil {
		t.Errorf("his report: %v, %v", res, err)
	}
	s.exec(`DELETE FROM domain_events`)
	s.mustReport(sandra, s.mael, days(date(2026, 11, 25), date(2026, 11, 25), whole))
	user := s.one(`SELECT user_id::text FROM users WHERE email = $1`, reto)
	if n := s.one(`SELECT ((SELECT count(*) FROM notifications WHERE user_id = $1::uuid) + (SELECT count(*) FROM domain_events WHERE 'user:' || $1 = ANY(scopes)))::text`, user); n != "0" {
		t.Errorf("%s notices or events of Sandra's report reached him", n)
	}
}

// A restriction that is recorded while his command waits for the child: he is asked for again under the lock, so his report waits for the office and
// his change is refused (UJ-10.E50).
func TestRestricted_whileACommandWaits(t *testing.T) {
	for _, c := range []string{"report", "change", "withdraw", "take back"} {
		t.Run(c, func(t *testing.T) {
			s := newSchool(t)
			own := s.mustReport(reto, s.mael, days(date(2026, 11, 23), date(2026, 11, 25), whole))
			past, err := s.report(reto, s.mael, days(date(2026, 11, 16), date(2026, 11, 16), whole), "", true)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			tx, err := s.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			// The restriction holds the child, as people's command does when the absences follow it.
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('absences:' || $1))`, s.mael); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
				SELECT $1::uuid, guardian_id, 'KESB 2026-9', '[2026-11-16,)', '2026-11-16' FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2`, s.mael, reto); err != nil {
				t.Fatal(err)
			}
			var res *absencesv1.ReportAbsenceResponse
			done := make(chan error, 1)
			go func() {
				var err error
				switch c {
				case "report":
					res, err = s.report(reto, s.mael, days(date(2026, 12, 1), date(2026, 12, 1), whole), "", false)
				case "change":
					_, err = s.change(reto, &absencesv1.ChangeAbsenceRequest{AbsenceId: own.Id, Version: 1, BackDay: date(2026, 11, 25)})
				case "withdraw":
					_, err = s.cancel(reto, own.Id, 1, "")
				default:
					_, err = s.svc.TakeBackReport(s.as(reto), &absencesv1.TakeBackReportRequest{IdempotencyKey: key(), RequestId: past.Request.RequestId})
				}
				done <- err
			}()
			s.waits()
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-done; c != "report" {
				want(t, "his "+c, err, codes.FailedPrecondition, "with_school")
			} else if err != nil || res.Absence != nil || res.Request.GetState() != absencesv1.AbsenceState_ABSENCE_STATE_WITH_SCHOOL {
				t.Errorf("his report counts at once: %v, %v", res, err)
			}
		})
	}
}
