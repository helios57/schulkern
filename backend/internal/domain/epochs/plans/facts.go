package plans

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Facts is what the feature tells the people pages of core (people.PlanFacts, slice 2C.5; ADR-24; UJ-17.S26,
// S52, S53): the enrolment card of the dashboard, a student's plan on her person page, and the follow-up of
// a coach move. A school without the feature has none of it.
type Facts struct{}

var _ people.PlanFacts = Facts{}

// catalogDB lets the reads of the people pages use the catalog's queries: the pool and the transaction both can.
func catalogDB(db people.Querier) (catalog.DB, bool) {
	c, ok := db.(catalog.DB)
	return c, ok
}

func day(t time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// Enrolment is the card of the epoch being planned with the state of
// the plans of the students enrolled today.
func (Facts) Enrolment(ctx context.Context, db people.Querier, now time.Time) (*corev1.EnrolmentStanding, error) {
	c, ok := catalogDB(db)
	if !ok {
		return nil, errors.New("plans: the people pages need a database with Exec")
	}
	e, list, err := cardEpoch(ctx, c, now)
	if err != nil || e == nil {
		return nil, err
	}
	st := e.StatusAt(now)
	out := &corev1.EnrolmentStanding{
		EpochNumber: int32(e.Number), FirstDay: day(e.First), LastDay: day(e.Last),
		EnrolmentFirstDay: day(e.EnrolFirst), EnrolmentLastDay: day(e.EnrolLast), EnrolmentClosesAt: e.ClosesAt,
		ClosingFirstDay: day(e.ClosingFirst), ClosingLastDay: day(e.ClosingLast),
	}
	switch {
	case st.State == catalog.EnrolmentOpen:
		out.Phase = 1
	case st.State == catalog.Planned && st.EnrolmentClosed:
		out.Phase = 2
	case st.State == catalog.Running && st.ClosingWeekNow:
		out.Phase = 4
	case st.State == catalog.Running:
		out.Phase = 3
	}
	// The running epoch is told apart from the epoch being planned.
	for _, r := range list {
		if rs := r.StatusAt(now); r.ID != e.ID && rs.State == catalog.Running {
			out.Running = &corev1.RunningEpoch{EpochNumber: int32(r.Number), FirstDay: day(r.First), LastDay: day(r.Last), ClosingWeek: rs.ClosingWeekNow}
			break
		}
	}
	err = db.QueryRow(ctx, `
		SELECT count(*)::integer,
		       (count(*) FILTER (WHERE pl.state = 'CONFIRMED'))::integer,
		       (count(*) FILTER (WHERE pl.state = 'SUBMITTED'))::integer,
		       (count(*) FILTER (WHERE coalesce(pl.state, '') NOT IN ('CONFIRMED', 'SUBMITTED') AND a.n = 0))::integer,
		       (count(*) FILTER (WHERE coalesce(pl.state, '') NOT IN ('CONFIRMED', 'SUBMITTED') AND a.n > 0))::integer
		FROM (SELECT DISTINCT student_id FROM student_enrollments WHERE active_period @> $1::date) e
		LEFT JOIN epoch_plans pl ON pl.student_id = e.student_id AND pl.epoch_id = $2::uuid
		CROSS JOIN LATERAL (SELECT count(*) AS n FROM enrolments en
		                    WHERE en.plan_id = pl.plan_id AND en.status NOT IN ('CANCELLED', 'REJECTED')) a`,
		catalog.Day(now).Format(time.DateOnly), e.ID).
		Scan(&out.Students, &out.Confirmed, &out.Submitted, &out.WithoutPlan, &out.Draft)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Plan is a student's plan of the epoch being planned with its band; the state is NONE before she saved a
// pick. nil without an epoch and for a student not enrolled today.
func (Facts) Plan(ctx context.Context, db people.Querier, now time.Time, studentID string) (*corev1.PlanStanding, error) {
	c, ok := catalogDB(db)
	if !ok {
		return nil, errors.New("plans: the people pages need a database with Exec")
	}
	e, _, err := cardEpoch(ctx, c, now)
	if err != nil || e == nil {
		return nil, err
	}
	// Only a student enrolled today has a plan to show.
	var enrolled bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date)`,
		studentID, catalog.Day(now).Format(time.DateOnly)).Scan(&enrolled); err != nil || !enrolled {
		return nil, err
	}
	out := &corev1.PlanStanding{EpochNumber: int32(e.Number)}
	var state string
	err = db.QueryRow(ctx, `
		SELECT state, (target_min_ws * 10)::integer, (target_max_ws * 10)::integer
		FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, studentID, e.ID).
		Scan(&state, &out.TargetMinTenths, &out.TargetMaxTenths)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		t, err := newTarget(ctx, db, now, studentID, e.ID)
		if err != nil {
			return nil, err
		}
		out.TargetMinTenths, out.TargetMaxTenths = int32(t.lo), int32(t.hi)
		return out, nil
	case err != nil:
		return nil, err
	}
	out.State = map[string]corev1.PlanStandingState{
		"DRAFT": corev1.PlanStandingState_PLAN_STANDING_STATE_DRAFT, "SUBMITTED": corev1.PlanStandingState_PLAN_STANDING_STATE_SUBMITTED,
		"CONFIRMED": corev1.PlanStandingState_PLAN_STANDING_STATE_CONFIRMED,
	}[state]
	return out, nil
}

// CoachShown lets the lists of the old and the new coach and the office reload: the plans, their open
// decisions and requests follow the students, because every coach view reads the coach of the day (PROFILES §3).
func (Facts) CoachShown(ctx context.Context, tx people.Querier, now time.Time, students, coaches []string) error {
	scopes := []string{events.ScopeOffice, events.ScopeTeachers}
	for _, c := range coaches {
		scopes = append(scopes, events.UserScope(c))
	}
	db, ok := tx.(events.DB)
	if !ok {
		return errors.New("plans: a coach move runs in a transaction")
	}
	for _, s := range students {
		payload, _ := proto.Marshal(&epochsv1.PlanChanged{StudentId: s})
		if err := events.Append(ctx, db, now, events.New{Scopes: scopes, Type: PlanEventType, EntityID: s, RowVersion: 1, Payload: payload}); err != nil {
			return err
		}
	}
	return nil
}

// CoachChanged lets the lists reload (CoachShown), and the moved students leave the old coach's coaching appointments from today on (slice 2F.9e,
// REQ-CUST-ACAD-054).
func (f Facts) CoachChanged(ctx context.Context, tx people.Querier, now time.Time, actor people.Actor, students, coaches []string) error {
	if err := f.CoachShown(ctx, tx, now, students, coaches); err != nil {
		return err
	}
	return leaveOldCoaches(ctx, tx, now, actor, students, coaches)
}

// LevelChanged lets the plan views of the student and her family draw the grid of her new level (slice 2D.15): the
// student's circle, the office and every teacher get the plan event, as for any change of her plan.
func (Facts) LevelChanged(ctx context.Context, tx people.Querier, now time.Time, studentID string, circle []string) error {
	db, ok := tx.(events.DB)
	if !ok {
		return errors.New("plans: a level change runs in a transaction")
	}
	scopes := []string{events.ScopeOffice, events.ScopeTeachers}
	for _, u := range circle {
		scopes = append(scopes, events.UserScope(u))
	}
	return planChangedFor(ctx, db, now, scopes, studentID)
}

// OwnGridEnrolments lists the student's enrolments in the epochs that are not over whose offering lies in her own time grid of
// that epoch (issue 361).
func (Facts) OwnGridEnrolments(ctx context.Context, tx people.Querier, now time.Time, studentID string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT en.enrolment_id::text FROM epoch_plans pl JOIN epochs e ON e.epoch_id = pl.epoch_id
		JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status NOT IN ('CANCELLED', 'REJECTED')
		JOIN module_offerings o ON o.offering_id = en.offering_id
		WHERE pl.student_id = $1::uuid AND upper(e.active_period) > $2::date
		  AND o.grid_id = student_grid_in_epoch($1::uuid, e.epoch_id, $2::date)`, studentID, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// cardEpoch is the epoch the dashboard card and the person page look at: the epoch being planned
// (catalog.Planning), with the epochs of the school year; nil when the year has none and when every epoch is
// over (the last one is then no epoch to plan: no card, no plan on the person page).
func cardEpoch(ctx context.Context, db catalog.DB, now time.Time) (*catalog.Epoch, []catalog.Epoch, error) {
	year, ok, err := catalog.YearOf(ctx, db, catalog.Day(now))
	if err != nil || !ok {
		return nil, nil, err
	}
	list, err := catalog.List(ctx, db, year.ID)
	if err != nil {
		return nil, nil, err
	}
	if e, ok := catalog.Planning(list, now); ok && e.StatusAt(now).State != catalog.Done {
		return &e, list, nil
	}
	return nil, nil, nil
}
