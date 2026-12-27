package seed_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/seed"
)

// REQ-TECH-QA-012: the demo has a template of the year report with the texts Schulkern brings along and begun reports that every visitor
// can go on writing; the reset puts them back also after somebody wrote, finished nothing and told nobody (run by TestReset_whatVisitorsDidGoes).
func visitYearReports(t *testing.T, pool *pgxpool.Pool) (gone func(t *testing.T)) {
	t.Helper()
	check := func(t *testing.T) {
		t.Helper()
		if n := scalar[int](t, pool, `SELECT count(*) FROM year_report_templates t JOIN school_levels l USING (level_id) WHERE l.name = '`+seed.ReportLevel+`' AND t.site_id IS NULL AND t.opens_on < '2026-10-05'`); n != 2 {
			t.Errorf("%d open templates of the level, want this year's and last year's", n)
		}
		if n := scalar[int](t, pool, `SELECT count(*) FROM year_reports`); n != len(seed.DemoReports) {
			t.Errorf("%d begun reports, want %d", n, len(seed.DemoReports))
		}
		if n := scalar[int](t, pool, `SELECT count(*) FROM year_report_suggestions x JOIN year_report_templates USING (template_id) JOIN school_levels l USING (level_id) WHERE l.name = '`+seed.RunningLevel+`'`); n != 3 {
			t.Errorf("%d text suggestions, want 3", n)
		}
		if n := scalar[int](t, pool, `SELECT count(*) FROM year_report_extras x JOIN year_reports r USING (report_id) JOIN year_report_templates t USING (template_id) JOIN school_levels l USING (level_id)
			WHERE l.name = '`+seed.SubjectsLevel+`' AND t.title = '`+seed.SubjectsTitle+`' AND t.encloses_overview`); n != 1 {
			t.Errorf("%d fields of one child in a report by subject, want 1", n)
		}
		// One report is with its reader, the persona Lukas Meier; his own of another child was read, with a note.
		if got := scalar[string](t, pool, `SELECT string_agg(s.first_name || ' ' || r.state || ' ' || u.last_name || ' ' || (SELECT count(*) FROM year_report_notes n WHERE n.report_id = r.report_id), ', ' ORDER BY s.first_name)
			FROM year_reports r JOIN students s USING (student_id) JOIN users u ON u.user_id = r.reader_user_id`); got != "Julia READING Meier 0, Mael READ Lang 1" {
			t.Errorf("the second reading: %s", got)
		}
		if n := scalar[int](t, pool, `SELECT count(*) FROM year_report_stages WHERE used AND due_on > '2026-10-05'`); n != 11 {
			t.Errorf("%d stages with a day, want 11", n)
		}
		want := 0
		for _, r := range seed.DemoReports {
			want += len(r.Sentences) + len(r.Texts)
		}
		// Beside them the finished report has the drafts of the modules, confirmed as they are.
		if n := scalar[int](t, pool, `SELECT count(*) FROM year_report_fields f JOIN year_report_blocks b USING (block_id) WHERE b.kind IN ('SENTENCE', 'FREE_TEXT', 'RUNNING_TEXT')`); n != want {
			t.Errorf("%d written fields, want %d", n, want)
		}
		// The finished one is read by the family of the persona Mirjam Keller, from the day of the reset on.
		if n := scalar[int](t, pool, `
			SELECT count(*) FROM year_report_versions v JOIN year_reports r USING (report_id) JOIN students s USING (student_id) JOIN student_guardians g USING (student_id)
			JOIN guardians m USING (guardian_id) JOIN users u ON u.user_id = m.user_id
			WHERE s.first_name = 'Leo' AND u.first_name = 'Mirjam' AND r.state = 'FINISHED' AND v.told_at IS NOT NULL AND v.visible_from = '2026-10-05' AND v.override_reason IS NULL`); n != 1 {
			t.Errorf("%d finished reports for the demo's guardian, want 1", n)
		}
		if n := scalar[int](t, pool, `SELECT count(*) FROM background_jobs WHERE kind LIKE 'learning.%'`); n != 0 {
			t.Errorf("%d jobs of the reports, want none", n)
		}
		if n := scalar[int](t, pool, `SELECT count(*) FROM students WHERE sex IS NOT NULL`); n != len(seed.DemoReportChildren) {
			t.Errorf("the sex of %d children, want %d", n, len(seed.DemoReportChildren))
		}
		if n := scalar[int](t, pool, `SELECT (SELECT count(*) FROM notifications) + (SELECT count(*) FROM admin_audit_log) + (SELECT count(*) FROM domain_events WHERE type LIKE 'schulkern.learning.%')`); n != 0 {
			t.Errorf("the reset left %d notices, audit rows and events", n)
		}
	}
	check(t)
	// A visitor writes for a child without a report and changes a begun one.
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO year_reports (student_id, academic_year_id, template_id, created_at)
		SELECT s.student_id, t.academic_year_id, t.template_id, now() FROM students s, year_report_templates t WHERE s.first_name = 'Samuel' LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE year_report_fields SET text = 'Text der Besucher'`); err != nil {
		t.Fatal(err)
	}
	// Another one corrects the finished report and asks for a print.
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO year_report_versions (report_id, version, content, content_checksum, pdf_sha256, finished_at, visible_from)
		SELECT report_id, 2, content, content_checksum, repeat('a', 64), finished_at, visible_from FROM year_report_versions`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO year_report_prints (requested_by, academic_year_id, state, reports, pdf_sha256, pdf_bytes, created_at, expires_at)
		SELECT u.user_id, y.academic_year_id, 'READY', 1, repeat('b', 64), 1, '2026-10-05', '2026-10-06' FROM users u, academic_years y WHERE u.first_name = 'Karin' LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	return func(t *testing.T) {
		check(t)
		if n := scalar[int](t, pool, `SELECT count(*) FROM year_report_prints`); n != 0 {
			t.Errorf("%d prints of the visitors are left", n)
		}
		if n := scalar[int](t, pool, `SELECT count(*) FROM unused_files WHERE file_key IN (repeat('a', 64), repeat('b', 64))`); n != 2 {
			t.Errorf("%d files of the visitors wait to be deleted, want 2", n)
		}
	}
}
