package seed_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-TECH-QA-012: the demo has a template of the year report with the texts Schulkern brings along and begun reports that every visitor
// can go on writing; the reset puts them back also after somebody wrote, finished nothing and told nobody.
func TestReset_theDemoHasBegunYearReports(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	check := func() {
		t.Helper()
		if n := scalar[int](t, pool, `SELECT count(*) FROM year_report_templates t JOIN school_levels l USING (level_id) WHERE l.name = '`+seed.ReportLevel+`' AND t.site_id IS NULL AND t.opens_on < '2026-10-05'`); n != 1 {
			t.Errorf("%d open templates of the level, want 1", n)
		}
		if n := scalar[int](t, pool, `SELECT count(*) FROM year_reports`); n != len(seed.DemoReports) {
			t.Errorf("%d begun reports, want %d", n, len(seed.DemoReports))
		}
		want := 0
		for _, r := range seed.DemoReports {
			want += len(r.Sentences) + len(r.Texts)
		}
		if n := scalar[int](t, pool, `SELECT count(*) FROM year_report_fields`); n != want {
			t.Errorf("%d written fields, want %d", n, want)
		}
		if n := scalar[int](t, pool, `SELECT count(*) FROM students WHERE sex IS NOT NULL`); n != len(seed.DemoReportChildren) {
			t.Errorf("the sex of %d children, want %d", n, len(seed.DemoReportChildren))
		}
		if n := scalar[int](t, pool, `SELECT (SELECT count(*) FROM notifications) + (SELECT count(*) FROM admin_audit_log) + (SELECT count(*) FROM domain_events WHERE type LIKE 'schulkern.learning.%')`); n != 0 {
			t.Errorf("the reset left %d notices, audit rows and events", n)
		}
	}
	resetAt(t, pool, townsDay)
	check()
	// A visitor writes for a child without a report and changes a begun one.
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO year_reports (student_id, academic_year_id, template_id, created_at)
		SELECT s.student_id, t.academic_year_id, t.template_id, now() FROM students s, year_report_templates t WHERE s.first_name = 'Mael'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE year_report_fields SET text = 'Text der Besucher'`); err != nil {
		t.Fatal(err)
	}
	resetAt(t, pool, townsDay)
	check()
}
