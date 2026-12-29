package evaluation

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
)

// module is one module of a student's epoch that is evaluated: a confirmed enrolment (a trial and study time, which has no sheet, are
// none; a module that does not count in the evaluation is one) or an approved self module. For a student on a feedback level
// (REQ-CUST-ACAD-051) an enrolment takes personal sentences instead of a completion, and a self module takes nothing.
type module struct {
	student, offering, selfModule, title string
	// status is the recorded status, "" for none.
	status string
	// feedback: the student is on a feedback level; written: her personal sentences are there.
	feedback, written bool
	// quiet: the enrolment came with a copy and the coach has not confirmed the plan, so the family hears nothing of it (enrolments.quiet).
	quiet bool
}

// pending tells whether the module still waits for its teacher (for a self module, the coach): nothing is recorded or written.
func (m module) pending() bool {
	if m.feedback {
		return !m.written
	}
	return m.status == ""
}

// open tells whether the module keeps the set of the epoch open for the notice: nothing is recorded, or *Bitte abmelden* waits for
// the coach, whose removal takes the module out of the set.
func (m module) open() bool { return m.status == "" || m.status == "REMOVAL_REQUESTED" }

// evaluatedModules reads the modules of an epoch that are evaluated: of one student, or of every student for "", ordered by student.
func evaluatedModules(ctx context.Context, db catalog.DB, now time.Time, e catalog.Epoch, student string) ([]module, error) {
	rows, err := db.Query(ctx, `
		SELECT pl.student_id::text, o.offering_id::text, '', m.title || coalesce(' · ' || o.group_label, ''), coalesce(mc.status, ''), coalesce(fe.text, '') <> '', en.quiet
		FROM epoch_plans pl
		JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status = 'CONFIRMED' AND NOT en.trial
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id AND `+modules.LivedKind+` <> 'STUDY_TIME'
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id
		LEFT JOIN offering_feedback_entries fe ON fe.enrolment_id = en.enrolment_id
		WHERE pl.epoch_id = $1::uuid AND ($2 = '' OR pl.student_id = NULLIF($2, '')::uuid)
		UNION ALL
		SELECT sm.student_id::text, '', sm.self_module_id::text, sm.title, coalesce(sc.status, ''), false, false
		FROM self_modules sm LEFT JOIN self_module_completions sc ON sc.self_module_id = sm.self_module_id
		WHERE sm.epoch_id = $1::uuid AND sm.state = 'APPROVED' AND ($2 = '' OR sm.student_id = NULLIF($2, '')::uuid)
		ORDER BY 1, 4, 2, 3`, e.ID, student)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m module, err error) {
		err = r.Scan(&m.student, &m.offering, &m.selfModule, &m.title, &m.status, &m.written, &m.quiet)
		return
	})
	if err != nil {
		return nil, err
	}
	students := make([]string, len(all))
	for i, m := range all {
		students[i] = m.student
	}
	modes, err := ModesIn(ctx, db, now, e, students...)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, m := range all {
		m.feedback = modes.Feedback(m.student)
		if m.feedback && m.selfModule != "" {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

// completionsOf reads the modules that take a completion, without those of a student on a feedback level.
func completionsOf(ctx context.Context, db catalog.DB, now time.Time, e catalog.Epoch, student string) ([]module, error) {
	all, err := evaluatedModules(ctx, db, now, e, student)
	return slices.DeleteFunc(all, func(m module) bool { return m.feedback }), err
}

// heardOf are the modules the family hears of.
func heardOf(list []module) []module {
	return slices.DeleteFunc(slices.Clone(list), func(m module) bool { return m.quiet })
}

// openOf counts the open modules.
func openOf(list []module) (n int) {
	for _, m := range list {
		if m.open() {
			n++
		}
	}
	return n
}
