package evaluation

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// module is one module of a student's epoch that takes a completion: a confirmed enrolment (a trial and study time, which has no
// sheet, are none; a module that does not count in the evaluation is one) or an approved self module.
type module struct {
	student, offering, selfModule, title string
	// status is the recorded status, "" for none.
	status string
}

// pending tells whether the module still waits for its teacher (for a self module, the coach): nothing is recorded.
func (m module) pending() bool { return m.status == "" }

// open tells whether the module keeps the set of the epoch open for the notice: nothing is recorded, or *Bitte abmelden* waits for
// the coach, whose removal takes the module out of the set.
func (m module) open() bool { return m.status == "" || m.status == "REMOVAL_REQUESTED" }

// modulesOf reads the modules of an epoch that take a completion: of one student, or of every student for "".
func modulesOf(ctx context.Context, db catalog.DB, epoch, student string) ([]module, error) {
	rows, err := db.Query(ctx, `
		SELECT pl.student_id::text, o.offering_id::text, '', m.title || coalesce(' · ' || o.group_label, ''), coalesce(mc.status, '')
		FROM epoch_plans pl
		JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status = 'CONFIRMED' AND NOT en.trial
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id AND m.kind <> 'STUDY_TIME'
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id
		WHERE pl.epoch_id = $1::uuid AND ($2 = '' OR pl.student_id = NULLIF($2, '')::uuid)
		UNION ALL
		SELECT sm.student_id::text, '', sm.self_module_id::text, sm.title, coalesce(sc.status, '')
		FROM self_modules sm LEFT JOIN self_module_completions sc ON sc.self_module_id = sm.self_module_id
		WHERE sm.epoch_id = $1::uuid AND sm.state = 'APPROVED' AND ($2 = '' OR sm.student_id = NULLIF($2, '')::uuid)
		ORDER BY 1, 4, 2, 3`, epoch, student)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (m module, err error) {
		err = r.Scan(&m.student, &m.offering, &m.selfModule, &m.title, &m.status)
		return
	})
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
