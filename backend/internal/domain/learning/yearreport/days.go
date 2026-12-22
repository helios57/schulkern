package yearreport

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
)

// The day *Sichtbar für Familien ab* of a template (REQ-CUST-ACAD-075, -076; slice 6B.3).

// dayFrom reads a day of a request; an absent one is none.
func dayFrom(d *commonv1.LocalDate) (*time.Time, bool) {
	if d == nil {
		return nil, true
	}
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	return &t, t.Year() == int(d.GetYear()) && t.Month() == time.Month(d.GetMonth()) && t.Day() == int(d.GetDay()) && t.Year() >= 2000 && t.Year() < 2200
}

func dayWords(t *time.Time) string {
	if t == nil {
		return ""
	}
	return iso(*t)
}

func dateOrNil(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := iso(*t)
	return &s
}

func dateProtoOrNil(t *time.Time) *commonv1.LocalDate {
	if t == nil {
		return nil
	}
	return dateProto(*t)
}

// followDay moves the finished reports of a template to its new day, as far as nobody was told about them: a family that knows of a report
// keeps it. When the day has come they are told at once, else by the job of that day.
func followDay(ctx context.Context, tx pgx.Tx, now time.Time, actor string, t *template, today time.Time) error {
	from := t.firstVisible(today)
	if _, err := tx.Exec(ctx, `
		UPDATE year_report_versions v SET visible_from = $2::date FROM year_reports r
		WHERE r.report_id = v.report_id AND r.template_id = $1::uuid AND r.state = 'FINISHED' AND v.told_at IS NULL AND v.visible_from IS NOT NULL
		  AND v.version = (SELECT max(o.version) FROM year_report_versions o WHERE o.report_id = r.report_id)`, t.id, iso(from)); err != nil {
		return err
	}
	if from.After(today) {
		return enqueueVisible(ctx, tx, now, from)
	}
	return tellVisible(ctx, tx, now, actor, "")
}
