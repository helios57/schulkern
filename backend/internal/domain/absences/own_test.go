package absences_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	"github.com/helios57/schulkern/backend/internal/domain/absences"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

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
