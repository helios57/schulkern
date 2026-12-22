package plans

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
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
// title, for the coach's to-do and the plan she reads (UJ-16.S50). students are UUIDs; only epochs that have not ended count.
func removalsOf(ctx context.Context, db catalog.DB, students []string, day string) ([]removal, error) {
	rows, err := db.Query(ctx, `
		SELECT en.enrolment_id::text, pl.epoch_id::text, st.student_id::text, st.first_name || ' ' || st.last_name,
		       m.title || coalesce(' · ' || o.group_label, ''), coalesce(u.first_name || ' ' || u.last_name, ''), mc.comment
		FROM module_completions mc
		JOIN enrolments en ON en.enrolment_id = mc.enrolment_id
		JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN students st ON st.student_id = pl.student_id
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id
		JOIN epochs e ON e.epoch_id = pl.epoch_id
		LEFT JOIN users u ON u.user_id = mc.recorded_by
		WHERE mc.status = 'REMOVAL_REQUESTED' AND en.status = 'CONFIRMED' AND NOT en.trial
		  AND pl.student_id = ANY($1::uuid[]) AND upper(e.active_period) > $2::date
		ORDER BY st.last_name, st.first_name, st.student_id, m.title, en.enrolment_id`, students, day)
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
