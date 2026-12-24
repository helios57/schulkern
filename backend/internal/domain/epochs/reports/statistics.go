package reports

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The statistics of a group of students (slice 2G.3; REQ-CUST-ACAD-019): one row per student with a report, with the figures of her report,
// and apart from them the students whose level has feedback, with how many of their offerings have personal sentences. The queries do not
// grow with the number of students.

// period is what a statistics covers: one epoch, or the school year.
type period struct {
	year   catalog.Year
	epochs []catalog.Epoch
	// epoch is the one shown; nil for the school year.
	epoch *catalog.Epoch
}

// covered are the epochs whose figures the period holds.
func (p period) covered() []catalog.Epoch {
	if p.epoch != nil {
		return []catalog.Epoch{*p.epoch}
	}
	return p.epochs
}

func (p period) days() (first, last time.Time) {
	if p.epoch != nil {
		return p.epoch.First, p.epoch.Last
	}
	return p.year.First, p.year.Last
}

// state is how far the period is: the state of the epoch (whatever its plans hold), or for a year running until its last epoch is over.
func (p period) state(now time.Time) epochsv1.ReportState {
	f := facts{now: now}
	if p.epoch != nil {
		return f.stateOf(*p.epoch, 1)
	}
	if yearComplete(now, p.epochs) {
		return epochsv1.ReportState_REPORT_STATE_ENDED
	}
	return epochsv1.ReportState_REPORT_STATE_RUNNING
}

// periodOf resolves the period of a request: the epoch named, the school year named, or (both empty) the last epoch that has started.
func periodOf(ctx context.Context, db catalog.DB, now time.Time, epochID, yearID string, wholeYear bool) (period, error) {
	if wholeYear {
		year, epochs, err := yearByRequest(ctx, db, now, yearID)
		return period{year: year, epochs: epochs}, err
	}
	year, epochs, err := epochsOf(ctx, db, now, epochID)
	if err != nil {
		return period{}, err
	}
	p := period{year: year, epochs: epochs}
	at := 0
	for i, e := range epochs {
		if e.ID == epochID || (epochID == "" && !e.First.After(catalog.Day(now))) {
			at = i
		}
	}
	p.epoch = &epochs[at]
	return p, nil
}

// feedbackCount counts a student's offerings in an epoch that get a feedback, and those with personal sentences for her.
type feedbackCount struct{ offerings, written int32 }

func loadFeedback(ctx context.Context, db catalog.DB, epochs []catalog.Epoch, students []string) (map[slot]feedbackCount, error) {
	ids := make([]string, len(epochs))
	for i, e := range epochs {
		ids[i] = e.ID
	}
	rows, err := db.Query(ctx, `
		SELECT pl.student_id::text, pl.epoch_id::text, count(*)::integer, (count(*) FILTER (WHERE fe.text <> ''))::integer
		FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status = 'CONFIRMED' AND NOT en.trial
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id AND `+modules.LivedKind+` <> 'STUDY_TIME'
		LEFT JOIN offering_feedback_entries fe ON fe.enrolment_id = en.enrolment_id
		WHERE pl.student_id = ANY($1::uuid[]) AND pl.epoch_id = ANY($2::uuid[]) GROUP BY 1, 2`, students, ids)
	if err != nil {
		return nil, err
	}
	out := map[slot]feedbackCount{}
	var k slot
	var c feedbackCount
	_, err = pgx.ForEachRow(rows, []any{&k.student, &k.epoch, &c.offerings, &c.written}, func() error { out[k] = c; return nil })
	return out, err
}

// statistics are the rows of a group in the order given, and their summary, as the person user reads them: a member of the staff reads no
// target of her own child, there as little as in the child's report (wish #472).
func statistics(ctx context.Context, db catalog.DB, now time.Time, user string, p period, students []string) (*epochsv1.Statistics, *facts, error) {
	epochs := p.covered()
	f, err := load(ctx, db, now, epochs, students)
	if err != nil {
		return nil, nil, err
	}
	written, err := loadFeedback(ctx, db, epochs, students)
	if err != nil {
		return nil, nil, err
	}
	rel, err := people.GuardianRelations(ctx, db, catalog.Day(now), user)
	if err != nil {
		return nil, nil, err
	}
	first, last := p.days()
	heads, err := headsOf(ctx, db, now, first, last, students)
	if err != nil {
		return nil, nil, err
	}
	out := &epochsv1.Statistics{State: p.state(now), AsOf: catalog.DateProto(catalog.Day(now))}
	for _, id := range students {
		if row := f.row(p, heads[id]); row != nil {
			if rel.GuardianOf(id) {
				row.Target = nil
				for _, e := range row.Epochs {
					e.Target = nil
				}
			}
			out.Rows = append(out.Rows, row)
		}
		fb, on := &epochsv1.FeedbackStatistics{StudentId: id, Name: heads[id].name, ClassName: heads[id].class, CoachName: heads[id].coach}, false
		for _, e := range epochs {
			k := slot{id, e.ID}
			if !f.present(k) || f.hasReport(k) || (p.epoch == nil && e.First.After(catalog.Day(now))) {
				continue
			}
			on = true
			fb.Offerings += written[k].offerings
			fb.Written += written[k].written
		}
		if on {
			out.Feedback = append(out.Feedback, fb)
		}
	}
	out.Summary = summarize(out.Rows, p.epoch != nil, out.State)
	return out, f, nil
}

// row is a student's line: the figures of her report of the period; nil when she has none.
func (f *facts) row(p period, h head) *epochsv1.StatisticsRow {
	out := &epochsv1.StatisticsRow{StudentId: h.id, Name: h.name, ClassName: h.class, CoachName: h.coach}
	if p.epoch != nil {
		k := slot{h.id, p.epoch.ID}
		if !f.hasReport(k) {
			return nil
		}
		list := f.counted(k)
		out.Figures = sum(list)
		out.Target = judge(f.stateOf(*p.epoch, len(list)), out.Figures, f.targets[k])
		out.Withdrawn = f.withdrawn(k)
		if !out.Figures.ByModules {
			out.AverageCompletedTenths, out.AverageEnrolledTenths = out.Figures.CompletedTenths, out.Figures.EnrolledTenths
			if catalog.Day(f.now).After(p.epoch.Last) {
				out.AveragedEpochs = 1
			}
		}
		return out
	}
	y := f.yearOf(h.id, p.epochs)
	if !y.reported {
		return nil
	}
	out.Figures, out.Target = y.figures, y.target
	out.AverageCompletedTenths, out.AverageEnrolledTenths, out.AveragedEpochs = y.average, y.averageEnrolled, y.averaged
	for i, e := range p.epochs {
		out.Withdrawn += f.withdrawn(slot{h.id, e.ID})
		out.Epochs = append(out.Epochs, &epochsv1.StatisticsEpoch{Number: int32(e.Number), State: y.epochs[i].State, HasReport: y.epochs[i].HasReport,
			Figures: y.epochs[i].Figures, Target: y.targets[i]})
	}
	return out
}

func (f *facts) withdrawn(k slot) (n int32) {
	if !f.hasReport(k) {
		return 0
	}
	for _, m := range f.modules[k] {
		if m.withdrawn && !m.excluded {
			n++
		}
	}
	return n
}

// summarize adds up the rows of a group. The averages of an epoch run over the students with weekly hours, those of a year over the ones
// with an epoch in their average (yearOf): somebody whose hours all lie in the epoch that runs has none yet and lowers nobody's. averaged is
// 0 while there is nothing to average: in a year before the first epoch is over, in an epoch while no completion is recorded. The students
// below the target are those whose target is judged.
func summarize(rows []*epochsv1.StatisticsRow, epoch bool, state epochsv1.ReportState) *epochsv1.StatisticsSummary {
	out := &epochsv1.StatisticsSummary{Students: int32(len(rows))}
	planned := epoch && state == epochsv1.ReportState_REPORT_STATE_PLANNED
	var done, enrolled, n int32
	recorded := state == epochsv1.ReportState_REPORT_STATE_ENDED
	for _, r := range rows {
		f := r.Figures
		if !f.ByModules {
			out.WithHours++
			if epoch || r.AveragedEpochs > 0 {
				n++
				done += r.AverageCompletedTenths
				enrolled += r.AverageEnrolledTenths
			}
			recorded = recorded || f.CompletedModules+f.NotCompletedModules > 0
		}
		out.OpenModules += f.OpenModules
		if f.NotCompletedModules > 0 {
			out.NotCompletedModules += f.NotCompletedModules
			out.NotCompletedStudents++
		}
		if planned || r.Target == nil || r.Target.Standing == epochsv1.TargetStanding_TARGET_STANDING_OPEN {
			continue
		}
		out.Judged++
		if r.Target.Standing == epochsv1.TargetStanding_TARGET_STANDING_UNDER {
			out.BelowTarget = append(out.BelowTarget, r.Name)
		}
	}
	if n > 0 {
		out.AverageCompletedTenths, out.AverageEnrolledTenths = roundedDiv(done, n), roundedDiv(enrolled, n)
		if !epoch || recorded {
			out.Averaged = n
		}
	}
	return out
}
