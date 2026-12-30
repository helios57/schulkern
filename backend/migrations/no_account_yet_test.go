package migrations_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// The deputies, the coach changes and the waves of before 0731 (REQ-CUST-GOV-009, -030, -065; issue 586): an appointment stays with what its families know,
// also when only an earlier change of it told them; the notices that were waiting go, every other job stays.
func TestNoAccountYet(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	if _, err := pool.Exec(ctx, `
		CREATE TABLE invitation_waves (wave_id uuid PRIMARY KEY);
		CREATE TABLE invitation_wave_members (user_id uuid PRIMARY KEY, wave_id uuid REFERENCES invitation_waves);
		CREATE TABLE coach_moves (student_id uuid PRIMARY KEY);
		CREATE TABLE coach_deputy_told (deputy_id uuid NOT NULL REFERENCES coach_deputies (deputy_id) ON DELETE CASCADE, student_id uuid NOT NULL, PRIMARY KEY (deputy_id, student_id));
		ALTER TABLE coach_deputies RENAME COLUMN families_told TO tell_families;
		ALTER TABLE coach_deputies ALTER COLUMN tell_families SET DEFAULT true;
		DELETE FROM coach_deputies;
		DELETE FROM background_jobs;
		INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at, tell_families)
		SELECT c.user_id, d.user_id, daterange(p.first, p.first + 5), '2026-11-01 08:00+01', p.tell
		FROM (SELECT user_id FROM users WHERE email = 'lukas.meier@example.ch') c, (SELECT user_id FROM users WHERE email <> 'lukas.meier@example.ch' ORDER BY email LIMIT 1) d,
		     (VALUES ('2026-11-02'::date, true), ('2026-11-09', false), ('2026-11-16', false)) p (first, tell);
		INSERT INTO coach_deputy_told SELECT deputy_id, student_id FROM coach_deputies, (SELECT student_id FROM students LIMIT 2) s WHERE lower(period) = '2026-11-09';
		INSERT INTO background_jobs (feature, kind, payload, status, run_at, created_at)
		VALUES ('core', 'people.coach_notices', '', 'QUEUED', '2026-11-01 08:00+01', '2026-11-01 08:00+01'), ('core', 'ops.maintenance', '', 'QUEUED', '2026-11-01 08:00+01', '2026-11-01 08:00+01')`,
		pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	sql, err := migrations.FS.ReadFile("0731_core_no_account_yet.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(sql), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	var deputies, jobs string
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT string_agg(to_char(lower(period), 'DD.MM.') || families_told, ', ' ORDER BY period) FROM coach_deputies),
		       (SELECT string_agg(kind, ', ') FROM background_jobs)`).Scan(&deputies, &jobs); err != nil {
		t.Fatal(err)
	}
	if want := "02.11.true, 09.11.true, 16.11.false"; deputies != want || jobs != "ops.maintenance" {
		t.Errorf("deputies %s, want %s; jobs %s", deputies, want, jobs)
	}
}
