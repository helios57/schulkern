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

// Enrolment is the card of the epoch being enrolled in (the one the catalog lists first) with the state of
// the plans of the students enrolled today.
func (Facts) Enrolment(ctx context.Context, db people.Querier, now time.Time) (*corev1.EnrolmentStanding, error) {
	c, ok := catalogDB(db)
	if !ok {
		return nil, errors.New("plans: the people pages need a database with Exec")
	}
	e, err := cardEpoch(ctx, c, now)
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

// Plan is a student's plan of the epoch being enrolled in with its band; the state is NONE before she saved a
// pick. nil without an epoch.
func (Facts) Plan(ctx context.Context, db people.Querier, now time.Time, studentID string) (*corev1.PlanStanding, error) {
	c, ok := catalogDB(db)
	if !ok {
		return nil, errors.New("plans: the people pages need a database with Exec")
	}
	e, err := cardEpoch(ctx, c, now)
	if err != nil || e == nil {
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
		lo, hi, err := newBand(ctx, db, studentID)
		if err != nil {
			return nil, err
		}
		out.TargetMinTenths, out.TargetMaxTenths = int32(lo), int32(hi)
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

// CoachChanged lets the lists of the old and the new coach and the office reload: the plans, their open
// decisions and requests follow the students, because every coach view reads the coach of the day (PROFILES §3).
func (Facts) CoachChanged(ctx context.Context, tx people.Querier, now time.Time, students, coaches []string) error {
	scopes := []string{events.ScopeOffice}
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

// cardEpoch is the epoch the dashboard card and the person page look at: the one whose enrolment window is
// open, else the one that waits for its first day, else the running one, else the next one to come, else the
// last; nil when the school year has none.
func cardEpoch(ctx context.Context, db catalog.DB, now time.Time) (*catalog.Epoch, error) {
	year, ok, err := catalog.YearOf(ctx, db, catalog.Day(now))
	if err != nil || !ok {
		return nil, err
	}
	list, err := catalog.List(ctx, db, year.ID)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	for _, want := range []func(st catalog.Status) bool{
		func(st catalog.Status) bool { return st.State == catalog.EnrolmentOpen },
		func(st catalog.Status) bool { return st.State == catalog.Planned && st.EnrolmentClosed },
		func(st catalog.Status) bool { return st.State == catalog.Running },
		func(st catalog.Status) bool { return st.State == catalog.Planned },
	} {
		for i := range list {
			if want(list[i].StatusAt(now)) {
				return &list[i], nil
			}
		}
	}
	return &list[len(list)-1], nil
}
