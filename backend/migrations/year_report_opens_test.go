package migrations_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// Templates of the year report that were there before 0395 (REQ-CUST-ACAD-073; UJ-02.S90): one whose reports are open tells nobody any more, the other gets
// the job of its day, without anybody saving it. The day is the school's: half past midnight in Zurich is still the day before in UTC.
func TestYearReportsThatOpenLater(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	if _, err := pool.Exec(ctx, `
		INSERT INTO year_report_templates (academic_year_id, level_id, title, language, opens_on, created_at, updated_at)
		SELECT y.academic_year_id, s.level_id, s.title, 'de-CH', s.opens_on::date, '2027-04-12 08:00+02', '2027-05-02 00:30+02'
		FROM (SELECT academic_year_id FROM academic_years ORDER BY period LIMIT 1) y,
		     (SELECT NULL::uuid AS level_id, 'open' AS title, '2027-05-02' AS opens_on UNION ALL (SELECT level_id, 'later', '2027-05-03' FROM school_levels LIMIT 1)) s`); err != nil {
		t.Fatal(err)
	}
	sql, err := migrations.FS.ReadFile("0395_learning_year_report_reading.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, last, ok := strings.Cut(string(sql), "UPDATE year_report_templates")
	if !ok {
		t.Fatal("the migration has another shape")
	}
	if _, err := pool.Exec(ctx, "UPDATE year_report_templates"+last, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := pool.QueryRow(ctx, `
		SELECT string_agg(t.title || ' ' || (t.opened_told_at IS NOT NULL) || ' ' || coalesce(to_char(j.run_at AT TIME ZONE 'Europe/Zurich', 'DD.MM. HH24:MI'), '-'), ', ' ORDER BY t.opens_on)
		FROM year_report_templates t LEFT JOIN background_jobs j ON j.kind = 'learning.year_report_opens' AND convert_from(j.payload, 'UTF8') = t.template_id::text`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "open true -, later false 03.05. 07:00"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
