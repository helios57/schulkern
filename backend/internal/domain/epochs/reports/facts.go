package reports

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// slot is one student in one epoch.
type slot struct{ student, epoch string }

// module is one module of a student's epoch as the figures and the lists read it: an enrolment that is confirmed, a trial or withdrawn,
// or an approved self module.
type module struct {
	student, epoch                 string
	enrolment, selfModule          string
	offering                       string
	title, subject, teachers, kind string
	tenths, colour                 int32
	// status is the completion as the table keeps it; "" for an open module, also after *Bitte abmelden*, which stays between the teacher
	// and the coach.
	status, comment  string
	tests, tasks     *int16
	trial, withdrawn bool
	// excluded: the module does not count in the evaluation (slice 2G.6).
	excluded   bool
	endedOn    *time.Time
	approvedBy string
}

func (m module) self() bool { return m.selfModule != "" }

// uncounted tells why the module is listed and in no sum; UNSPECIFIED for a counted one. A module that does not count keeps what it is:
// a withdrawn one is withdrawn, a trial a trial and study time study time.
func (m module) uncounted() epochsv1.UncountedReason {
	switch {
	case m.withdrawn:
		return epochsv1.UncountedReason_UNCOUNTED_REASON_WITHDRAWN
	case m.trial:
		return epochsv1.UncountedReason_UNCOUNTED_REASON_TRIAL
	case m.kind == "STUDY_TIME":
		return epochsv1.UncountedReason_UNCOUNTED_REASON_STUDY_TIME
	case m.excluded:
		return epochsv1.UncountedReason_UNCOUNTED_REASON_EXCLUDED
	}
	return epochsv1.UncountedReason_UNCOUNTED_REASON_UNSPECIFIED
}

// facts are the modules, the targets and the evaluation of some students in some epochs, read with a fixed number of queries for any
// number of students.
type facts struct {
	now     time.Time
	modules map[slot][]module
	targets map[slot]plans.Target
	modes   map[string]evaluation.Modes
	here    map[slot]bool
	// levels are the levels of the students in each epoch, and shown those whose reports list the modules that do not count.
	levels map[string]map[string]string
	shown  map[string]bool
}

// uncounted are the modules a report lists under *Nicht gezählt*: one that does not count only when the student's level shows such modules.
func (f *facts) uncounted(k slot) []module {
	var out []module
	for _, m := range pick(f.modules[k], false) {
		if !m.excluded || f.shown[f.levels[k.epoch][k.student]] {
			out = append(out, m)
		}
	}
	return out
}

// counted are the modules of the slot that are in the sums, uncounted those that are only listed.
func (f *facts) counted(k slot) []module { return pick(f.modules[k], true) }

func pick(list []module, counted bool) []module {
	var out []module
	for _, m := range list {
		if (m.uncounted() == epochsv1.UncountedReason_UNCOUNTED_REASON_UNSPECIFIED) == counted {
			out = append(out, m)
		}
	}
	return out
}

// present tells whether the student was at the school in the epoch: one who joined later or left before has no report of it and is in no
// statistics of it.
func (f *facts) present(k slot) bool { return f.here[k] || len(f.modules[k]) > 0 }

// hasReport tells whether the student was at the school in the epoch and has completion sheets in it (REQ-CUST-ACAD-051).
func (f *facts) hasReport(k slot) bool { return f.present(k) && !f.modes[k.epoch].Feedback(k.student) }

// noReport is the refusal when none of the epochs has a report: her level gets feedback, or she was not at the school.
func (f *facts) noReport(student string, epochs ...catalog.Epoch) error {
	for _, e := range epochs {
		if f.present(slot{student, e.ID}) {
			return errFeedback
		}
	}
	return errNotEnrolled
}

// loadPresence reads in which of the epochs each student was enrolled at the school.
func (f *facts) loadPresence(ctx context.Context, db catalog.DB, students, ids []string) error {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT se.student_id::text, e.epoch_id::text FROM epochs e JOIN student_enrollments se ON se.active_period && e.active_period
		WHERE se.student_id = ANY($1::uuid[]) AND e.epoch_id = ANY($2::uuid[])`, students, ids)
	if err != nil {
		return err
	}
	var k slot
	_, err = pgx.ForEachRow(rows, []any{&k.student, &k.epoch}, func() error { f.here[k] = true; return nil })
	return err
}

// load reads the facts. An enrolment that waits for the draw counts only while its epoch has not started (it is part of the plan's
// total); a withdrawn one is that of an enrolment that ended after the epoch started (cancel_reason WITHDRAWN).
func load(ctx context.Context, db catalog.DB, now time.Time, epochs []catalog.Epoch, students []string) (*facts, error) {
	f := &facts{now: now, modules: map[slot][]module{}, targets: map[slot]plans.Target{}, modes: map[string]evaluation.Modes{}, here: map[slot]bool{}}
	ids, planned := make([]string, len(epochs)), []string{}
	for i, e := range epochs {
		ids[i] = e.ID
		if e.First.After(catalog.Day(now)) {
			planned = append(planned, e.ID)
		}
	}
	rows, err := db.Query(ctx, `
		SELECT pl.student_id::text, pl.epoch_id::text, en.enrolment_id::text, o.offering_id::text, m.title || coalesce(' · ' || o.group_label, ''),
		       coalesce(su.name, ''), coalesce(su.colour, 0)::integer, `+modules.LivedKind+`, m.excluded_from_evaluation, coalesce((o.workload_ws * 10)::integer, 0),
		       CASE WHEN mc.status = 'COMPLETED' AND mc.upgrades IS NULL AND mc.retake_on IS NOT NULL THEN 'COMPLETED_UPGRADE'
		            WHEN mc.status = 'REMOVAL_REQUESTED' THEN '' ELSE coalesce(mc.status, '') END,
		       coalesce(mc.comment, ''), mc.tests_percent, mc.tasks_percent, en.trial, en.status = 'CANCELLED', en.cancelled_at
		FROM epoch_plans pl
		JOIN enrolments en ON en.plan_id = pl.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN subjects su ON su.subject_id = m.subject_id
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id AND en.status = 'CONFIRMED' AND NOT en.trial
		WHERE pl.student_id = ANY($1::uuid[]) AND pl.epoch_id = ANY($2::uuid[])
		  AND NOT en.quiet AND (en.status = 'CONFIRMED' OR (en.status = 'REQUESTED' AND pl.epoch_id = ANY($3::uuid[]))
		       OR (en.status = 'CANCELLED' AND en.cancel_reason = 'WITHDRAWN' AND NOT en.trial))
		ORDER BY o.weekday NULLS LAST, o.first_window, m.title COLLATE "und-x-icu", o.group_label, en.enrolment_id`, students, ids, planned)
	if err != nil {
		return nil, err
	}
	var m module
	if _, err := pgx.ForEachRow(rows, []any{&m.student, &m.epoch, &m.enrolment, &m.offering, &m.title, &m.subject, &m.colour, &m.kind, &m.excluded, &m.tenths, &m.status, &m.comment,
		&m.tests, &m.tasks, &m.trial, &m.withdrawn, &m.endedOn}, func() error {
		if m.status == "" {
			m.comment, m.tests, m.tasks = "", nil, nil
		}
		k := slot{m.student, m.epoch}
		f.modules[k] = append(f.modules[k], m)
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `
		SELECT sm.student_id::text, sm.epoch_id::text, sm.self_module_id::text, sm.title, (sm.workload_ws * 10)::integer, coalesce(c.status, ''),
		       coalesce(c.comment, ''), coalesce(u.first_name || ' ' || u.last_name, '')
		FROM self_modules sm LEFT JOIN self_module_completions c ON c.self_module_id = sm.self_module_id
		LEFT JOIN users u ON u.user_id = sm.decided_by
		WHERE sm.student_id = ANY($1::uuid[]) AND sm.epoch_id = ANY($2::uuid[]) AND sm.state = 'APPROVED'
		ORDER BY sm.title COLLATE "und-x-icu", sm.self_module_id`, students, ids)
	if err != nil {
		return nil, err
	}
	m = module{kind: "SELF"}
	if _, err := pgx.ForEachRow(rows, []any{&m.student, &m.epoch, &m.selfModule, &m.title, &m.tenths, &m.status, &m.comment, &m.teachers}, func() error {
		k := slot{m.student, m.epoch}
		f.modules[k] = append(f.modules[k], m)
		return nil
	}); err != nil {
		return nil, err
	}
	if f.shown, err = evaluation.ShowsExcluded(ctx, db); err != nil {
		return nil, err
	}
	f.levels = map[string]map[string]string{}
	for _, e := range epochs {
		if len(f.shown) > 0 {
			if f.levels[e.ID], err = evaluation.LevelsIn(ctx, db, now, e, students); err != nil {
				return nil, err
			}
		}
		if f.modes[e.ID], err = evaluation.ModesIn(ctx, db, now, e, students...); err != nil {
			return nil, err
		}
	}
	if err := f.loadPresence(ctx, db, students, ids); err != nil {
		return nil, err
	}
	return f, f.loadTargets(ctx, db, epochs, students, ids)
}

// loadTargets reads the target of each plan, and for a student without a plan the one a new plan would get. An individual target whose
// values are those of a band of her level is that band (as in the coach's list).
func (f *facts) loadTargets(ctx context.Context, db catalog.DB, epochs []catalog.Epoch, students, ids []string) error {
	bands, err := catalog.AllLevelBands(ctx, db)
	if err != nil {
		return err
	}
	rows, err := db.Query(ctx, `
		SELECT student_id::text, epoch_id::text, (target_min_ws * 10)::integer, (target_max_ws * 10)::integer, target_individual
		FROM epoch_plans WHERE student_id = ANY($1::uuid[]) AND epoch_id = ANY($2::uuid[])`, students, ids)
	if err != nil {
		return err
	}
	var k slot
	var t plans.Target
	if _, err := pgx.ForEachRow(rows, []any{&k.student, &k.epoch, &t.Min, &t.Max, &t.Individual}, func() error { f.targets[k] = t; return nil }); err != nil {
		return err
	}
	for _, e := range epochs {
		levels, err := evaluation.LevelsIn(ctx, db, f.now, e, students)
		if err != nil {
			return err
		}
		missing := map[string]string{}
		for _, s := range students {
			k := slot{s, e.ID}
			t, ok := f.targets[k]
			if !ok {
				missing[s] = levels[s]
				continue
			}
			own := bands[levels[s]]
			if len(own) == 0 {
				own = catalog.DefaultBands()
			}
			for _, b := range own {
				t.Individual = t.Individual && (int32(b.From) != t.Min || int32(b.To) != t.Max)
			}
			f.targets[k] = t
		}
		if len(missing) == 0 {
			continue
		}
		targets, err := plans.TargetsWithoutPlan(ctx, db, e.ID, missing)
		if err != nil {
			return err
		}
		for s, t := range targets {
			f.targets[slot{s, e.ID}] = t
		}
	}
	return nil
}

// loadDetails adds what only the report of one student shows: the teachers of the offerings and who approved the withdrawals.
func (f *facts) loadDetails(ctx context.Context, db catalog.DB) error {
	var ids []string
	for _, list := range f.modules {
		for _, m := range list {
			if m.offering != "" {
				ids = append(ids, m.offering)
			}
		}
	}
	rows, err := db.Query(ctx, `
		SELECT t.offering_id::text, string_agg(u.first_name || ' ' || u.last_name, ', ' ORDER BY u.last_name, u.first_name)
		FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id WHERE t.offering_id = ANY($1::uuid[]) GROUP BY 1`, ids)
	if err != nil {
		return err
	}
	teachers := map[string]string{}
	var id, name, student string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { teachers[id] = name; return nil }); err != nil {
		return err
	}
	rows, err = db.Query(ctx, `
		SELECT DISTINCT ON (r.target_id, r.student_id) r.target_id::text, r.student_id::text, u.first_name || ' ' || u.last_name
		FROM override_requests r JOIN users u ON u.user_id = r.decided_by
		WHERE r.kind = $2 AND r.status = 'APPROVED' AND r.target_id = ANY($1::uuid[])
		ORDER BY r.target_id, r.student_id, r.decided_at DESC`, ids, plans.KindWithdrawRequest)
	if err != nil {
		return err
	}
	approved := map[slot]string{}
	if _, err := pgx.ForEachRow(rows, []any{&id, &student, &name}, func() error { approved[slot{student, id}] = name; return nil }); err != nil {
		return err
	}
	for _, list := range f.modules {
		for i, m := range list {
			if m.offering == "" {
				continue
			}
			list[i].teachers = teachers[m.offering]
			if m.withdrawn {
				list[i].approvedBy = approved[slot{m.student, m.offering}]
			}
		}
	}
	return nil
}

// completed and open are two of the three groups of a counted module; the third is not completed.
func (m module) completed() bool { return completions.CountsAsCompleted(m.status) }
func (m module) open() bool      { return m.status == "" }
