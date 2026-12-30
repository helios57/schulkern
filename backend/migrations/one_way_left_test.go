package migrations_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// The check-in and the year reports of before 0736 and 0737 (REQ-CUST-SAFE-001, REQ-CUST-ACAD-071; issue 586): the results of the half-days stay, a begun report
// keeps the template it has with the texts in it, and what stood in the one before goes with the reminders of single fields.
func TestOneWayLeft(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	if _, err := pool.Exec(ctx, `
		ALTER TABLE roll_call_rules ADD COLUMN ticking boolean NOT NULL DEFAULT false;
		ALTER TABLE roll_call_settings ADD COLUMN late_count smallint NOT NULL DEFAULT 5, ADD COLUMN late_weeks smallint NOT NULL DEFAULT 4;
		ALTER TABLE roll_call_results DROP CONSTRAINT roll_call_results_held_check,
			ADD CONSTRAINT roll_call_results_held_check CHECK (held IN ('', 'HERE', 'BEEN', 'OPEN', 'EXCUSED'));
		ALTER TABLE year_reports ADD COLUMN previous_template_id uuid REFERENCES year_report_templates (template_id) ON DELETE SET NULL;
		CREATE TABLE year_report_reminders (student_id uuid);
		DELETE FROM roll_call_results;
		DELETE FROM notifications;
		INSERT INTO roll_call_results (student_id, day, half, result, held)
		SELECT s.student_id, '2027-01-08', h.half, h.result, h.held FROM (SELECT student_id FROM students LIMIT 1) s,
			(VALUES (1, 'PRESENT', 'HERE'), (3, 'UNREPORTED', 'OPEN')) h (half, result, held);
		INSERT INTO year_report_templates (academic_year_id, level_id, title, language, opens_on, updated_at, created_at)
		SELECT academic_year_id, level_id, 'Bericht ' || n.name, 'de-CH', '2027-05-03', '2027-01-08', '2027-01-08' FROM academic_years, (VALUES ('Mittelstufe'), ('Oberstufe')) n (name)
		JOIN school_levels l ON l.name = CASE n.name WHEN 'Mittelstufe' THEN 'Primarschule' ELSE 'Orientierungsschule' END WHERE academic_years.name = '2026/27';
		INSERT INTO year_report_sections (template_id, position, title, updated_at) SELECT template_id, 1, title, '2027-01-08' FROM year_report_templates;
		INSERT INTO year_reports (student_id, academic_year_id, template_id, previous_template_id, created_at)
		SELECT (SELECT student_id FROM students LIMIT 1), n.academic_year_id, n.template_id, p.template_id, '2027-01-08' FROM year_report_templates n, year_report_templates p
		WHERE n.title = 'Bericht Oberstufe' AND p.title = 'Bericht Mittelstufe';
		INSERT INTO year_report_extras (report_id, section_id, position, title, updated_at)
		SELECT report_id, section_id, 1, 'Feld im ' || s.title, '2027-01-08' FROM year_reports, year_report_sections s;
		INSERT INTO year_report_fields (report_id, extra_id, text, updated_at) SELECT report_id, extra_id, title, '2027-01-08' FROM year_report_extras;
		INSERT INTO notifications (user_id, kind, category, payload, subject_kind, subject_id, created_at, mail_state)
		SELECT user_id, k, 'learning.year_report', '', 'ACCOUNT', user_id, '2027-01-08', 'PORTAL' FROM users, unnest(ARRAY['learning.year_report_reminded', 'learning.year_report_due']) k
		WHERE email = 'ruth.ammann@example.ch'`, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"0736_safety_everybody_is_ticked.sql", "0737_learning_begun_report_keeps_its_template.sql"} {
		sql, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql), pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, c := range [][2]string{
		{`SELECT string_agg(half || ' ' || result || ' ' || held, ', ' ORDER BY half) FROM roll_call_results`, "1 PRESENT , 3 UNREPORTED OPEN"},
		{`SELECT string_agg(t.title, ', ') FROM year_reports JOIN year_report_templates t USING (template_id)`, "Bericht Oberstufe"},
		{`SELECT string_agg(text, ', ') FROM year_report_fields`, "Feld im Bericht Oberstufe"},
		{`SELECT string_agg(title, ', ') FROM year_report_extras`, "Feld im Bericht Oberstufe"},
		{`SELECT string_agg(kind, ', ') FROM notifications`, "learning.year_report_due"},
	} {
		var got string
		if err := pool.QueryRow(ctx, c[0]).Scan(&got); err != nil || got != c[1] {
			t.Errorf("%s: %q %v, want %q", c[0], got, err, c[1])
		}
	}
}
