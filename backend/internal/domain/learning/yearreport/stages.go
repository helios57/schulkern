package yearreport

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// The timeline of a template (YEAR-REPORT §5; slice 6B.7; REQ-CUST-ACAD-073): from when the reports are open, and four stages with a name of the
// school and a last day. A day that has passed blocks nothing.

// The places of the stages in template.stages.
const (
	stageFeedback = iota
	stageWriting
	stageReading
	stageFinish
)

// maxStageName is the most characters of a name, maxRemind the most days a reminder comes before the end of a stage.
const (
	maxStageName  = 40
	maxRemind     = 30
	defaultRemind = 7
)

var stageNames = [4]string{"FEEDBACK", "WRITING", "READING", "FINISHED"}

type stage struct {
	name string
	used bool
	due  *time.Time
}

func newStages() [4]stage { return [4]stage{{used: true}, {used: true}, {used: true}, {used: true}} }

func loadStages(ctx context.Context, db Querier, templates map[string]*template, ids []string) error {
	rows, err := db.Query(ctx, `SELECT template_id::text, stage, name, used, due_on FROM year_report_stages WHERE template_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	var in, which string
	var x stage
	_, err = pgx.ForEachRow(rows, []any{&in, &which, &x.name, &x.used, &x.due}, func() error {
		templates[in].stages[slices.Index(stageNames[:], which)] = x
		x.due = nil // the next row gets a day of its own
		return nil
	})
	return err
}

func stageProto(i int) learningv1.YearReportStage { return learningv1.YearReportStage(i + 1) }

func stagesProto(t *template) []*learningv1.YearReportTimelineStage {
	out := make([]*learningv1.YearReportTimelineStage, len(t.stages))
	for i, x := range t.stages {
		out[i] = &learningv1.YearReportTimelineStage{Stage: stageProto(i), Name: x.name, Used: x.used, DueOn: dateProtoOrNil(x.due)}
	}
	return out
}

// timelineWords is a timeline as the audit trail shows it.
func timelineWords(opens time.Time, remind int, stages [4]stage, dated *time.Time, month bool) string {
	parts := []string{iso(opens)}
	for i, x := range stages {
		w := stageNames[i]
		if x.name != "" {
			w += " «" + x.name + "»"
		}
		if !x.used {
			w += " -"
		} else if x.due != nil {
			w += " " + iso(*x.due)
		}
		parts = append(parts, w)
	}
	parts = append(parts, strconv.Itoa(remind))
	switch {
	case dated != nil && month:
		parts = append(parts, "DATED "+dated.Format("2006-01"))
	case dated != nil:
		parts = append(parts, "DATED "+iso(*dated))
	}
	return strings.Join(parts, " · ")
}

// datedFrom reads the date of the reports; one with only a month stands on its first day.
func datedFrom(d *learningv1.YearReportDate) (*time.Time, bool, error) {
	day, ok := dayFrom(d.GetDay())
	if !ok || d != nil && day == nil {
		return nil, false, bad("dated")
	}
	if day != nil && d.GetMonthOnly() {
		first := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
		return &first, true, nil
	}
	return day, false, nil
}

func (t *template) datedProto() *learningv1.YearReportDate {
	if t.dated == nil {
		return nil
	}
	return &learningv1.YearReportDate{Day: dateProto(*t.dated), MonthOnly: t.datedMonth}
}

// timelineFrom reads and checks the timeline of a request.
func timelineFrom(req *learningv1.SaveYearReportTimelineRequest) (opens time.Time, stages [4]stage, err error) {
	day, ok := dayFrom(req.GetOpensOn())
	if !ok || day == nil {
		return opens, stages, bad("opens_on")
	}
	if opens = *day; req.GetRemindDays() < 0 || req.GetRemindDays() > maxRemind {
		return opens, stages, bad("remind_days")
	}
	if len(req.GetStages()) != len(stages) {
		return opens, stages, bad("stages")
	}
	last, before := opens, 0
	for i, x := range req.GetStages() {
		n := strconv.Itoa(i + 1)
		if x.GetStage() != stageProto(i) {
			return opens, stages, bad("stages")
		}
		due, ok := dayFrom(x.GetDueOn())
		if !ok {
			return opens, stages, bad("due_on:" + n)
		}
		stages[i] = stage{name: strings.Join(strings.Fields(x.GetName()), " "), used: x.GetUsed(), due: due}
		switch {
		case tooLong(stages[i].name, maxStageName):
			return opens, stages, bad("name:" + n)
		case !x.GetUsed() && i != stageFeedback && i != stageReading:
			return opens, stages, bad("used:" + n)
		}
		if !x.GetUsed() {
			stages[i].due = nil // its field is gone from the page: once the stage is used again it asks for a day of its own
			continue
		}
		if due == nil {
			continue
		}
		if due.Before(last) {
			return opens, stages, bad("order:" + n + ":" + strconv.Itoa(before))
		}
		last, before = *due, i+1
	}
	return opens, stages, nil
}

// SaveYearReportTimeline saves from when the reports are open and the stages.
func (s *Templates) SaveYearReportTimeline(ctx context.Context, req *learningv1.SaveYearReportTimelineRequest) (*learningv1.SaveYearReportTimelineResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	opens, stages, err := timelineFrom(req)
	if err != nil {
		return nil, err
	}
	dated, month, err := datedFrom(req.GetDated())
	if err != nil {
		return nil, err
	}
	out := &learningv1.SaveYearReportTimelineResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportTimeline", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.edit(ctx, tx, now, byTemplate, req.GetTemplateId(), "template")
		if err != nil {
			return err
		}
		if t.version != req.GetRowVersion() {
			return errStale
		}
		remind := int(req.GetRemindDays())
		was, is := timelineWords(t.opensOn, t.remindDays, t.stages, t.dated, t.datedMonth), timelineWords(opens, remind, stages, dated, month)
		if out.RowVersion, out.SavedAt = t.version, stamp(now); was == is {
			return nil
		}
		out.RowVersion++
		// With a day ahead the reports are closed until then, also when they were open before: on that day everybody hears of it.
		if _, err := tx.Exec(ctx, `UPDATE year_report_templates SET opens_on = $2::date, remind_days = $3, dated_on = $7::date, dated_month = $8, updated_by = $4::uuid, updated_at = $5, row_version = row_version + 1,
			opened_told_at = CASE WHEN $2::date <= $6::date THEN opened_told_at END WHERE template_id = $1::uuid`,
			t.id, iso(opens), remind, p.UserID, now, iso(dayOf(now)), dateOrNil(dated), month); err != nil {
			return err
		}
		for i, x := range stages {
			if _, err := tx.Exec(ctx, `
				INSERT INTO year_report_stages (template_id, stage, name, used, due_on) VALUES ($1::uuid, $2, $3, $4, $5::date)
				ON CONFLICT (template_id, stage) DO UPDATE SET name = EXCLUDED.name, used = EXCLUDED.used, due_on = EXCLUDED.due_on`,
				t.id, stageNames[i], x.name, x.used, dateOrNil(x.due)); err != nil {
				return err
			}
		}
		// Without the stage nobody reads as the second any more: what is with a reader is a draft again.
		if !stages[stageReading].used {
			if _, err := tx.Exec(ctx, `UPDATE year_reports SET state = 'DRAFT', reader_user_id = NULL, row_version = row_version + 1 WHERE template_id = $1::uuid AND state = 'READING'`, t.id); err != nil {
				return err
			}
		}
		if err := queueTimeline(ctx, tx, now, t.id, opens, remind, stages); err != nil {
			return err
		}
		return s.changed(ctx, tx, now, p, t.id, "timeline", was, is)
	})
	if err != nil {
		return nil, s.done("saving the timeline", err)
	}
	return out, nil
}
