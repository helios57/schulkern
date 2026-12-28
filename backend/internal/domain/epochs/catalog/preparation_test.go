package catalog_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-07.E20 (Go side; REQ-CUST-GOV-062, REQ-CUST-ACAD-084): staff plan the epochs of a school year in preparation, for everybody else its ID is
// an unknown one, before its first day and after it.
func TestEpochsOfAYearInPreparation(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	as := func(role authz.Role) context.Context {
		return session.WithPrincipal(ctx, session.Principal{UserID: key(), SessionID: "s", Roles: role})
	}
	var next string
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-08-01)') RETURNING academic_year_id::text`).Scan(&next); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(at(2027, time.January, 11, 8, 0))
	saved, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: next, Dates: nextYearDates(16, 1)})
	if err != nil {
		t.Fatal(err)
	}
	// Who prepares the epochs of a released year (REQ-CUST-ACAD-105) does not read a year in preparation: that stays with the school admin.
	var petra string
	if err := s.pool.QueryRow(ctx, `INSERT INTO epoch_preparers (user_id, named_at) SELECT user_id, $1 FROM users WHERE last_name = 'Lang' RETURNING user_id::text`, s.clock.Now()).Scan(&petra); err != nil {
		t.Fatal(err)
	}
	named := session.WithPrincipal(ctx, session.Principal{UserID: petra, SessionID: "s", Roles: authz.RoleTeacher})
	planners, others := []authz.Role{authz.RoleSchoolAdmin}, []authz.Role{authz.RoleGuardian, authz.RoleStudentOS, authz.RoleFinanceAdmin, authz.RoleDPOAuditor}
	for _, now := range []time.Time{at(2027, time.January, 11, 8, 0), at(2027, time.July, 20, 8, 0), at(2027, time.August, 20, 8, 0)} {
		s.clock.Set(now)
		current := now.Before(at(2027, time.July, 3, 0, 0))
		for _, role := range planners {
			if got, err := s.svc.ListEpochs(as(role), &epochsv1.ListEpochsRequest{YearId: next}); err != nil || len(got.Epochs) != 1 {
				t.Errorf("%s, role %d: %v %v", now, role, got, err)
			}
			// Between two years the year in preparation is the only one to plan, so it is what an unnamed year means to staff.
			if got, err := s.svc.ListEpochs(as(role), &epochsv1.ListEpochsRequest{}); err != nil || (got.YearId == next) == current || got.Years[len(got.Years)-1].Id != next {
				t.Errorf("%s, role %d, no year named: %v %v", now, role, got, err)
			}
		}
		_, known := s.svc.ListEpochs(named, &epochsv1.ListEpochsRequest{YearId: next})
		_, unknown := s.svc.ListEpochs(named, &epochsv1.ListEpochsRequest{YearId: key()})
		if code(known) != code(unknown) || msg(known) != msg(unknown) || current && code(known) != codes.InvalidArgument {
			t.Errorf("%s, the named person: %v, for an unknown year %v", now, known, unknown)
		}
		if got, err := s.svc.ListEpochs(named, &epochsv1.ListEpochsRequest{}); err != nil || got.YearId == next || slices.ContainsFunc(got.Years, func(y *epochsv1.EpochYear) bool { return y.Id == next }) {
			t.Errorf("%s, the named person, no year named: %v %v", now, got, err)
		}
		for _, role := range append([]authz.Role{authz.RoleTeacher, authz.RoleSecretary}, others...) {
			if _, err := s.svc.ListEpochs(as(role), &epochsv1.ListEpochsRequest{YearId: next}); code(err) != codes.PermissionDenied || msg(err) != "preparer" {
				t.Errorf("%s, role %d lists the epochs: %v", now, role, err)
			}
		}
		for _, role := range others {
			if _, err := catalog.Find(as(role), s.pool, saved.Epoch.Id); !errors.Is(err, catalog.ErrNotFound) {
				t.Errorf("role %d finds the epoch: %v", role, err)
			}
			if _, err := catalog.Get(as(role), s.pool, saved.Epoch.Id); !errors.Is(err, catalog.ErrNotFound) {
				t.Errorf("role %d gets the epoch: %v", role, err)
			}
			if _, ok, err := catalog.YearByID(as(role), s.pool, next); ok || err != nil {
				t.Errorf("role %d reads the year: %v", role, err)
			}
		}
		if ahead, again, err := catalog.YearAheadUntil(ctx, s.pool, next, now); err != nil || !ahead || !again.Equal(at(now.Year(), now.Month(), now.Day()+1, 0, 0)) {
			t.Errorf("%s: ahead %v until %s, %v", now, ahead, again, err)
		}
	}
}

// Live events about a school year in preparation reach staff alone; about a released one everybody (REQ-CUST-GOV-062).
func TestScopes_ofAYearInPreparation(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	now := at(2027, time.January, 11, 8, 0)
	s.clock.Set(now)
	var next, offering, student string
	if err := s.pool.QueryRow(ctx, `
		WITH y AS (INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-08-01)') RETURNING academic_year_id),
		     e AS (INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		           SELECT academic_year_id, 1, '[2027-08-16,2027-10-02)', tstzrange('2027-07-05T00:00+02', '2027-07-09T12:00+02'), '[2027-09-27,2027-10-02)', 1 FROM y RETURNING epoch_id),
		     o AS (INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
		           SELECT (SELECT module_id FROM modules LIMIT 1), epoch_id, 'RELEASED', $1, $1, $1 FROM e RETURNING offering_id)
		SELECT (SELECT academic_year_id::text FROM y), offering_id::text, (SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY student_id LIMIT 1) FROM o`, now).
		Scan(&next, &offering, &student); err != nil {
		t.Fatal(err)
	}
	circle, err := catalog.CircleOf(ctx, s.pool, now, student)
	if err != nil || len(circle) < 2 {
		t.Fatalf("the circle of the student: %v %v", circle, err)
	}
	check := func(released bool) {
		t.Helper()
		got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, false, "")
		if err != nil || slices.Equal(got, []string{"office", "teachers"}) == released {
			t.Errorf("released %v: an offering reaches %v, %v", released, got, err)
		}
		if got, err = catalog.OfferingScopes(ctx, s.pool, now, offering, false, student); err != nil || slices.Contains(got, "user:"+circle[0]) != released {
			t.Errorf("released %v: a personal offering reaches %v, %v", released, got, err)
		}
		if got, err = catalog.OfferingCircle(ctx, s.pool, now, offering, student); err != nil || (len(got) > 0) != released {
			t.Errorf("released %v: %v hear of a personal offering, %v", released, got, err)
		}
		date := 11
		if released {
			date = 12
		}
		if _, err := s.svc.SetYearPlanningDate(s.admin, &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: key(), YearId: next, Date: d(2027, 1, date)}); err != nil {
			t.Fatal(err)
		}
		if n := s.count(`SELECT count(*) FROM domain_events WHERE entity_id = $1::uuid AND scopes @> '{school}'`, next); (n > 0) != released {
			t.Errorf("released %v: %d events about the year for everybody", released, n)
		}
	}
	check(false)
	if _, err := s.pool.Exec(ctx, `UPDATE academic_years SET released_at = $1 WHERE released_at IS NULL`, now); err != nil {
		t.Fatal(err)
	}
	check(true)
	s.pool.Close()
	if _, err := catalog.OfferingCircle(ctx, s.pool, now, offering, student); err == nil {
		t.Error("closed pool")
	}
}
