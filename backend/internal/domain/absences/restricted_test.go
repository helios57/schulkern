package absences_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/absences"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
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
