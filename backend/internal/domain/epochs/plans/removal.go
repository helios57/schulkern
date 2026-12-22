package plans

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// removalAsked tells whether a teacher set the enrolment to *Bitte abmelden* on its completion sheet (slice 2F.9; REQ-CUST-ACAD-018).
func removalAsked(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, enrolment string) (bool, error) {
	var asked bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM module_completions WHERE enrolment_id = $1::uuid AND status = 'REMOVAL_REQUESTED')`,
		enrolment).Scan(&asked)
	return asked, err
}

// removalCause is the cancel_reason of an enrolment that a person ends (DATA-MODEL, enrolments): WITHDRAWN (*abgebrochen* in the
// reports) for a place the student held while its epoch runs, else REMOVED. An entry that waited for a decision, the draw or a place never
// took part, a trial is removed entirely (REQ-CUST-ACAD-021), and *Bitte abmelden* of a teacher says the enrolment was a mistake
// (slice 2F.9; REQ-CUST-ACAD-018): none of them leaves a trace in the reports. held says that she held the place, started that the
// epoch has begun.
func removalCause(ctx context.Context, tx pgx.Tx, enrolment string, held, started bool) (string, error) {
	if !held || !started {
		return "REMOVED", nil
	}
	if asked, err := removalAsked(ctx, tx, enrolment); err != nil || asked {
		return "REMOVED", err
	}
	return "WITHDRAWN", nil
}

// removalsOf lists the enrolments of the students that a teacher marked *Bitte abmelden* and that are still held, by student name and
// title, for the coach's to-do and the plan she reads (UJ-16.S50). students are UUIDs. A report stays open until the coach acts, also after
// its epoch: a sheet may be filled in weeks later, and the coach of the next school year inherits it.
func removalsOf(ctx context.Context, db catalog.DB, students []string) ([]removal, error) {
	rows, err := db.Query(ctx, `
		SELECT en.enrolment_id::text, pl.epoch_id::text, st.student_id::text, st.first_name || ' ' || st.last_name,
		       m.title || coalesce(' · ' || o.group_label, ''), coalesce(u.first_name || ' ' || u.last_name, ''), mc.comment
		FROM module_completions mc
		JOIN enrolments en ON en.enrolment_id = mc.enrolment_id
		JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN students st ON st.student_id = pl.student_id
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN users u ON u.user_id = mc.recorded_by
		WHERE mc.status = 'REMOVAL_REQUESTED' AND en.status = 'CONFIRMED' AND NOT en.trial
		  AND pl.student_id = ANY($1::uuid[])
		ORDER BY st.last_name, st.first_name, st.student_id, m.title, en.enrolment_id`, students)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x removal, err error) {
		err = r.Scan(&x.enrolment, &x.epoch, &x.student, &x.name, &x.title, &x.teacher, &x.comment)
		return
	})
}

// removal is one enrolment that waits for the coach's *Abmelden*.
type removal struct{ enrolment, epoch, student, name, title, teacher, comment string }

// removeReported is *Abmelden* after *Bitte abmelden* in a school year that ended (slice 2F.10; REQ-CUST-ACAD-018, UJ-16.E61): the plans of that
// year are read-only, but a sheet filled in in the summer may still report a wrong enrolment. The student's coach (summerCoach) and the
// school admin take the student out entirely, without a reason; there is no window, no waitlist and, for an epoch of a whole-year series, no later
// epoch that would be split off (RemoveFromSeries keeps the running year). done is false for
// any other removal and any other caller, whom Withdraw answers as always.
func (s *Service) removeReported(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *epochsv1.WithdrawRequest, out *epochsv1.WithdrawResponse) (done bool, err error) {
	var student, plan, epoch, offering string
	err = tx.QueryRow(ctx, `
		SELECT pl.student_id::text, pl.plan_id::text, pl.epoch_id::text, en.offering_id::text
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN epochs e ON e.epoch_id = pl.epoch_id
		JOIN academic_years y ON y.academic_year_id = e.academic_year_id JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id
		WHERE en.enrolment_id = $1::uuid AND ($2 = '' OR pl.student_id::text = $2) AND upper(y.period) <= $3::date
		  AND en.status = 'CONFIRMED' AND mc.status = 'REMOVAL_REQUESTED'`,
		req.GetEnrolmentId(), req.GetStudentId(), catalog.Day(now).Format(time.DateOnly)).Scan(&student, &plan, &epoch, &offering)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !p.Roles.Has(authz.RoleSchoolAdmin) {
		if ok, err := summerCoach(ctx, tx, now, p, student); err != nil || !ok {
			return false, err
		}
	}
	if err := lockForEnrolment(ctx, tx, req.GetEnrolmentId(), student); err != nil {
		return false, err
	}
	// The teacher may have taken the report back while this waited for the plan.
	tag, err := tx.Exec(ctx, `
		UPDATE enrolments en SET status = 'CANCELLED', cancelled_at = $2, cancel_reason = 'REMOVED', updated_at = $2, row_version = row_version + 1
		WHERE enrolment_id = $1::uuid AND status = 'CONFIRMED'
		  AND EXISTS (SELECT 1 FROM module_completions mc WHERE mc.enrolment_id = en.enrolment_id AND mc.status = 'REMOVAL_REQUESTED')`, req.GetEnrolmentId(), now)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	if err := evaluation.SettleAlone(ctx, tx, p.UserID, now, plan); err != nil {
		return false, err
	}
	if err := s.touched(ctx, tx, now, student, offering); err != nil {
		return false, err
	}
	// The coach of the summer is told when the school admin removes: nobody is enrolled, so the student's circle of the day has no coach.
	coach, err := catalog.CoachFor(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return false, err
	}
	if err := s.onBehalfRemoved(ctx, tx, p, now, student, offering, coach); err != nil {
		return false, err
	}
	out.Plan, err = s.answer(ctx, tx, now, p.UserID, student, epoch)
	return true, err
}
