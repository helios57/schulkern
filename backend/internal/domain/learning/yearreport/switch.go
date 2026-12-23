package yearreport

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// A child changes her level or site after her report began (YEAR-REPORT §4; slice 6B.7; REQ-CUST-ACAD-071; UJ-02.E83): the report keeps its template until
// the coach chooses the other one, and no text goes: what has no field in the template is listed, and the way back puts it into its field again.

// versionsOf are the finished versions; none of a report that nobody began.
func (r *report) versionsOf() []version {
	if r == nil {
		return nil
	}
	return r.versions
}

// other is the template a begun report can get: that of the child's level and site now, else the one it had before.
func (c *child) other() (id string, back bool) {
	switch {
	case c.report == nil || len(c.report.versions) > 0 || c.report.state == stateReading:
		return "", false
	case c.natural != "" && c.natural != c.report.previous && c.natural != c.templateID:
		return c.natural, false
	case c.report.previous != "" && c.report.previous != c.templateID:
		return c.report.previous, c.natural != c.report.previous
	}
	return "", false
}

func otherTemplate(ctx context.Context, tx pgx.Tx, v *view) (*learningv1.YearReportOtherTemplate, error) {
	id, back := v.child.other()
	if id == "" {
		return nil, nil
	}
	out := &learningv1.YearReportOtherTemplate{TemplateId: id, Back: back}
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(l.name, ''), coalesce(s.name, '') FROM year_report_templates t LEFT JOIN school_levels l USING (level_id) LEFT JOIN sites s ON s.site_id = t.site_id
		WHERE t.template_id = $1::uuid`, id).Scan(&out.LevelName, &out.SiteName); err != nil {
		return nil, err
	}
	var level string
	var since *time.Time
	err := tx.QueryRow(ctx, `
		SELECT l.name, coalesce(
		    (SELECT lower(h.period) FROM student_level_history h WHERE h.student_id = $1::uuid AND h.academic_year_id = $2::uuid AND h.period @> $3::date),
		    (SELECT sl.from_day FROM student_levels sl WHERE sl.student_id = $1::uuid AND sl.academic_year_id = $2::uuid AND sl.from_day <= $3::date))
		FROM school_levels l WHERE l.level_id = student_level_id($1::uuid, $3::date, $3::date)`, v.child.id, v.year.id, iso(v.child.day)).Scan(&level, &since)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if level != "" && v.template.level != "" && level != v.template.level {
		out.NewLevel, out.Since = level, dateProtoOrNil(since)
	}
	return out, nil
}

// outside are the texts of the report that stand in fields of another template.
func outside(ctx context.Context, tx pgx.Tx, now time.Time, v *view, school string) ([]*learningv1.YearReportOutsideText, error) {
	if v.child.report == nil {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT s.template_id::text FROM year_report_fields f JOIN year_report_blocks b USING (block_id) JOIN year_report_sections s USING (section_id)
		WHERE f.report_id = $1::uuid AND s.template_id <> $2::uuid AND (f.text <> '' OR f.sentence_id IS NOT NULL)`, v.child.report.id, v.template.id)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	others, err := loadTemplates(ctx, tx, now, ids)
	if err != nil {
		return nil, err
	}
	facts := v.child.facts(school, v.year.name)
	var out []*learningv1.YearReportOutsideText
	for k, f := range v.child.report.fields {
		for _, t := range others {
			b, _ := t.block(k.block)
			if b == nil {
				continue
			}
			text := ""
			if f.text != nil {
				text = *f.text
			} else if x, ok := b.sentence(f.sentence); ok {
				text = filled(t, beginsWith(t.language, b.begins, x.text), facts)
			}
			if text != "" {
				out = append(out, &learningv1.YearReportOutsideText{Name: b.name, Text: text})
			}
		}
	}
	slices.SortFunc(out, func(a, b *learningv1.YearReportOutsideText) int { return strings.Compare(a.Name+a.Text, b.Name+b.Text) })
	return out, nil
}

// SwitchYearReportTemplate gives a report the other template.
func (s *Reports) SwitchYearReportTemplate(ctx context.Context, req *learningv1.SwitchYearReportTemplateRequest) (*learningv1.SwitchYearReportTemplateResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.SwitchYearReportTemplateResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SwitchYearReportTemplate", out, func(tx pgx.Tx, now time.Time) error {
		look := func() (*view, error) {
			v, err := s.open(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId())
			switch {
			case err != nil:
				return nil, err
			case !v.rights.coach:
				return nil, errDenied
			case v.final:
				return nil, errFinished
			case v.child.report.correcting():
				return nil, status.Error(codes.FailedPrecondition, "correcting")
			case v.child.report != nil && v.child.report.state == stateReading:
				return nil, status.Error(codes.FailedPrecondition, "reading")
			}
			if id, _ := v.child.other(); id == "" || id != req.GetTemplateId() {
				return nil, bad("template_id")
			}
			return v, nil
		}
		v, err := look()
		if err != nil {
			return err
		}
		reportID, err := lockReport(ctx, tx, now, v.child.id, v.year.id, v.template.id, req.GetTemplateId())
		if err != nil {
			return err
		}
		if v, err = look(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE year_reports SET template_id = $2::uuid, previous_template_id = template_id WHERE report_id = $1::uuid`, reportID, req.GetTemplateId()); err != nil {
			return err
		}
		// The pages of the people of both templates load again.
		if err := s.touched(ctx, tx, now, reportID, v); err != nil {
			return err
		}
		return reportChanged(ctx, tx, now, req.GetTemplateId(), v.child.id, v.year.id, now.UnixMilli())
	})
	if isForeignKey(err) {
		return nil, errStale // the other template was deleted in this moment
	}
	if err != nil {
		return nil, s.done("changing the template of a report", err)
	}
	return out, nil
}
