package evaluation

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// Comments is what the *Jahresbericht* prints of a student's offerings (people.CompletionComments; REQ-CUST-ACAD-014, -052): per epoch
// in which her level has completion sheets the teachers' comments of the sheets, and on *Rückmeldung, im Jahresbericht* the year
// summary of each module; on *Rückmeldung* alone nothing.
type Comments struct{}

var _ people.CompletionComments = Comments{}

// CommentsOf reads the comments of a student in a school year.
func (Comments) CommentsOf(ctx context.Context, tx pgx.Tx, now time.Time, student, year string) ([]people.CompletionComment, error) {
	y, ok, err := catalog.YearByID(ctx, tx, year)
	if err != nil || !ok {
		return nil, err
	}
	epochs, err := catalog.List(ctx, tx, year)
	if err != nil {
		return nil, err
	}
	var out []people.CompletionComment
	var last time.Time
	for _, e := range epochs {
		if e.First.After(last) {
			last = e.First
		}
		modes, err := ModesIn(ctx, tx, now, e, student)
		if err != nil {
			return nil, err
		}
		if modes.Feedback(student) {
			continue
		}
		rows, err := tx.Query(ctx, `
			SELECT m.title || coalesce(' · ' || o.group_label, ''), mc.comment
			FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status = 'CONFIRMED' AND NOT en.trial
			JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id AND mc.comment <> '' AND mc.status <> 'REMOVAL_REQUESTED'
			JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
			WHERE pl.student_id = $1::uuid AND pl.epoch_id = $2::uuid ORDER BY m.title COLLATE "und-x-icu", o.offering_id`, student, e.ID)
		if err != nil {
			return nil, err
		}
		c := people.CompletionComment{Epoch: e.Number}
		if _, err := pgx.ForEachRow(rows, []any{&c.Module, &c.Text}, func() error { out = append(out, c); return nil }); err != nil {
			return nil, err
		}
	}
	if mode, err := yearMode(ctx, tx, now, y, last, student); err != nil || mode != ModeYearReport {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT m.title, ys.text FROM year_summaries ys JOIN modules m ON m.module_id = ys.module_id
		WHERE ys.student_id = $1::uuid AND ys.academic_year_id = $2::uuid AND ys.text <> '' ORDER BY m.title COLLATE "und-x-icu", ys.module_id`, student, year)
	if err != nil {
		return nil, err
	}
	var c people.CompletionComment
	_, err = pgx.ForEachRow(rows, []any{&c.Module, &c.Text}, func() error { out = append(out, c); return nil })
	return out, err
}
