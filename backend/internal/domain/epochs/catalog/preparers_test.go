package catalog_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The narrow right of whoever prepares the epochs (issue #559; REQ-CUST-ACAD-105): every limit of a save, and that each failed read is an error.
func TestSaveEpoch_namedPerson(t *testing.T) {
	s := newSite(t)
	petra := s.teacher("Lang")
	ctx := session.WithPrincipal(t.Context(), petra)
	short := func(first, last int) *epochsv1.EpochDates {
		return &epochsv1.EpochDates{FirstDay: d(2027, 4, first), LastDay: d(2027, 4, last), EnrolmentFirstDay: d(2027, 4, 5), EnrolmentLastDay: d(2027, 4, 9),
			EnrolmentClosesAt: "18:00", ClosingFirstDay: d(2027, 4, last), ClosingLastDay: d(2027, 4, last)}
	}
	save := func(id string, dates *epochsv1.EpochDates) (*epochsv1.SaveEpochResponse, error) {
		return s.svc.SaveEpoch(ctx, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: id, Dates: dates, OverrideReason: "Absicht"})
	}
	if _, err := save("", short(26, 30)); code(err) != codes.PermissionDenied || msg(err) != "preparer" {
		t.Errorf("before she is named: %v", err)
	}
	if _, err := s.svc.SaveEpoch(ctx, &epochsv1.SaveEpochRequest{}); code(err) != codes.PermissionDenied {
		t.Errorf("the right is asked before what she sent: %v", err)
	}
	s.exec(`INSERT INTO epoch_preparers (user_id, named_at) VALUES ($1::uuid, $2)`, petra.UserID, s.clock.Now())
	made, err := save("", short(26, 30))
	if err != nil || made.Epoch.GetNumber() != 6 {
		t.Fatalf("she makes an epoch: %v %v", made, err)
	}
	if _, err := save("", short(26, 30)); code(err) != codes.AlreadyExists || msg(err) != "epoch" {
		t.Errorf("the same days a second time: %v", err)
	}
	if _, err := save(made.Epoch.Id, short(20, 29)); code(err) != codes.PermissionDenied || msg(err) != "overlap" {
		t.Errorf("an overlap: %v", err)
	}
	s.exec(`INSERT INTO module_offerings (module_id, epoch_id, grid_id, kind, status, released_at, created_at, updated_at)
		SELECT m.module_id, $1::uuid, g.time_grid_id, 'SELF', 'RELEASED', $2, $2, $2 FROM modules m, time_grids g WHERE g.is_default ORDER BY m.module_id LIMIT 1`, made.Epoch.Id, s.clock.Now())
	if _, err := save(made.Epoch.Id, short(26, 29)); code(err) != codes.FailedPrecondition || msg(err) != "released" {
		t.Errorf("after a release: %v", err)
	}
	// Without the role of the team the name alone is no right.
	gone := petra
	gone.Roles = authz.RoleGuardian
	if named, err := catalog.IsPreparer(ctx, s.pool, gone); err != nil || named {
		t.Errorf("no longer of the team: %v %v", named, err)
	}
	if admin, err := catalog.Prepares(ctx, s.pool, petra); err != nil || admin {
		t.Errorf("she is taken for the school admin: %v %v", admin, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := catalog.Prepares(cancelled, s.pool, petra); err == nil {
		t.Error("a failed read is no answer")
	}
	s.exec(`ALTER TABLE epoch_preparers RENAME TO gone`)
	if _, err := save("", short(26, 30)); code(err) != codes.Internal {
		t.Errorf("a save while nobody can say who prepares: %v", err)
	}
	if _, err := s.svc.ListEpochs(ctx, &epochsv1.ListEpochsRequest{}); code(err) != codes.Internal {
		t.Errorf("the list while nobody can say who prepares: %v", err)
	}
}

// Who hears of a change to an enrolment that came with a copy: the coach alone, until she has confirmed the plan.
func TestEnrolledCircle(t *testing.T) {
	s := newSite(t)
	ctx, now := t.Context(), s.clock.Now()
	day := now.Format(time.DateOnly)
	var student, coach string
	if err := s.pool.QueryRow(ctx, `SELECT s.student_id::text, `+catalog.CoachSQL("s.student_id", "$1::date")+`::text FROM students s JOIN users u ON u.user_id = s.user_id
		WHERE `+catalog.CoachSQL("s.student_id", "$1::date")+` IS NOT NULL ORDER BY s.student_id LIMIT 1`, day).Scan(&student, &coach); err != nil {
		t.Fatal(err)
	}
	offering := s.uuid(`INSERT INTO module_offerings (module_id, epoch_id, grid_id, kind, status, released_at, created_at, updated_at)
		SELECT m.module_id, e.epoch_id, g.time_grid_id, 'SELF', 'RELEASED', $1, $1, $1 FROM modules m, time_grids g, epochs e WHERE g.is_default AND e.number = 3
		ORDER BY m.module_id LIMIT 1 RETURNING offering_id::text`, now)
	s.exec(`WITH p AS (INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
			SELECT $1::uuid, epoch_id, 1, 10, $3, $3 FROM epochs WHERE number = 3 RETURNING plan_id)
		INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at) SELECT plan_id, $2::uuid, 'CONFIRMED', $3, $3 FROM p`, student, offering, now)
	all, err := catalog.CircleOf(ctx, s.pool, now, student)
	if err != nil || len(all) < 2 {
		t.Fatalf("the circle: %v %v", all, err)
	}
	if got, err := catalog.EnrolledCircle(ctx, s.pool, now, student, offering); err != nil || !slices.Equal(got, all) {
		t.Errorf("an enrolment of her own: %v %v, want %v", got, err, all)
	}
	s.exec(`UPDATE enrolments SET quiet = true WHERE offering_id = $1::uuid`, offering)
	if got, err := catalog.EnrolledCircle(ctx, s.pool, now, student, offering); err != nil || !slices.Equal(got, []string{coach}) {
		t.Errorf("one that came with a copy: %v %v, want the coach %s", got, err, coach)
	}
	s.exec(`ALTER TABLE enrolments RENAME COLUMN quiet TO gone`)
	if _, err := catalog.EnrolledCircle(ctx, s.pool, now, student, offering); err == nil {
		t.Error("a failed read is no answer")
	}
	if got := catalog.ReaderID(ctx); got != "" {
		t.Errorf("a job reads as %q", got)
	}
}
