package yearreport

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// The feedback of the offerings beside a running text (YEAR-REPORT §4a; slice 6B.5; REQ-CUST-ACAD-076; UJ-02.S18, E94). It is never put into the
// text by itself: the coach ticks what she put into her words, and nothing here guesses it from them.

// mark is what a coach did with the feedback of an offering.
type mark struct {
	state string
	at    time.Time
}

var markProto = map[string]learningv1.YearReportFeedbackMark{
	"":          learningv1.YearReportFeedbackMark_YEAR_REPORT_FEEDBACK_MARK_UNSPECIFIED,
	"WORKED_IN": learningv1.YearReportFeedbackMark_YEAR_REPORT_FEEDBACK_MARK_WORKED_IN,
	"NOT_USED":  learningv1.YearReportFeedbackMark_YEAR_REPORT_FEEDBACK_MARK_NOT_USED,
}

// loadMarks reads the ticks of reports by module.
func loadMarks(ctx context.Context, db Querier, reports []string) (map[string]map[string]mark, error) {
	rows, err := db.Query(ctx, `SELECT report_id::text, module_id::text, state, set_at FROM year_report_worked_in WHERE report_id = ANY($1::uuid[])`, reports)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]mark{}
	var in, module string
	var m mark
	_, err = pgx.ForEachRow(rows, []any{&in, &module, &m.state, &m.at}, func() error {
		if out[in] == nil {
			out[in] = map[string]mark{}
		}
		out[in][module] = m
		return nil
	})
	return out, err
}

// pending reports whether the feedback of the field waits for the coach: she neither put it into her text nor set it aside. The personal
// sentences stand for the whole feedback of their offering.
func (f *field) pending() bool { return f.aside && f.key.part == partPersonal && f.mark.state == "" }

// changedSince reports whether the feedback changed after the coach ticked it.
func (f *field) changedSince() bool {
	m := f.modules[0]
	return f.mark.state != "" && (m.Personal.At.After(f.mark.at) || m.General.At.After(f.mark.at))
}

// feedbackOf puts the parts of an offering together, as the coach reads them beside her text.
func feedbackOf(out *learningv1.YearReportFeedback, f *field) *learningv1.YearReportFeedback {
	if out == nil {
		out = &learningv1.YearReportFeedback{ModuleId: f.key.item, Title: f.name(), Mark: markProto[f.mark.state]}
		for _, w := range teachers(f.modules...) {
			out.Teachers = append(out.Teachers, w.name)
		}
	}
	switch f.key.part {
	case partOpening:
		out.Opening = plain(f.spans)
	case partGeneral:
		out.General = plain(f.spans)
	default:
		out.Personal, out.Draft, out.Changed = plain(f.spans), f.state == draft, f.changedSince()
	}
	return out
}

// MarkYearReportFeedback saves what the coach did with the feedback of an offering.
func (s *Reports) MarkYearReportFeedback(ctx context.Context, req *learningv1.MarkYearReportFeedbackRequest) (*learningv1.MarkYearReportFeedbackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetModuleId()) {
		return nil, bad("module_id")
	}
	out := &learningv1.MarkYearReportFeedbackResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "MarkYearReportFeedback", out, func(tx pgx.Tx, now time.Time) error {
		// Once without a lock, so a refused tick makes no report, and once more under it.
		look := func() (*view, *field, error) {
			v, err := s.open(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId())
			if err != nil {
				return nil, nil, err
			}
			if v.final {
				return nil, nil, errFinished
			}
			for _, ch := range v.chapters {
				for _, f := range ch.fields {
					if !f.aside || f.key.item != req.GetModuleId() || f.key.part != partPersonal {
						continue
					}
					if !v.rights.whole && !v.rights.own[fieldKey{block: f.key.block}] {
						return nil, nil, errDenied
					}
					return v, f, nil
				}
			}
			if v.rights.whole {
				return nil, nil, bad("module_id")
			}
			return nil, nil, errDenied
		}
		v, _, err := look()
		if err != nil {
			return err
		}
		reportID, err := lockReport(ctx, tx, now, v.child.id, v.year.id, v.template.id)
		if isForeignKey(err) {
			return errStale
		}
		if err != nil {
			return err
		}
		v, f, err := look()
		if err != nil {
			return err
		}
		state := stored(markProto, req.GetMark())
		if state == f.mark.state && !f.changedSince() {
			return nil
		}
		if state == "" {
			_, err = tx.Exec(ctx, `DELETE FROM year_report_worked_in WHERE report_id = $1::uuid AND module_id = $2::uuid`, reportID, f.key.item)
		} else {
			_, err = tx.Exec(ctx, `
				INSERT INTO year_report_worked_in (report_id, module_id, state, set_by, set_at) VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5)
				ON CONFLICT (report_id, module_id) DO UPDATE SET state = EXCLUDED.state, set_by = EXCLUDED.set_by, set_at = EXCLUDED.set_at`, reportID, f.key.item, state, p.UserID, now)
		}
		if err != nil {
			return err
		}
		return s.touched(ctx, tx, now, reportID, v)
	})
	if err != nil {
		return nil, s.done("ticking a feedback", err)
	}
	return out, nil
}
