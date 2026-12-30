package migrations_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// The calendar links of before 0735 (REQ-CUST-COMM-009; issue 586): the link of an account stays, that of a child without a login ends, and with it the notices of
// the links the office renewed.
func TestOwnCalendarLinks(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	if _, err := pool.Exec(ctx, `
		ALTER TABLE ical_feeds ALTER COLUMN user_id DROP NOT NULL, ADD COLUMN student_id uuid UNIQUE REFERENCES students (student_id) ON DELETE CASCADE,
			ADD CONSTRAINT ical_feeds_one_owner CHECK ((user_id IS NULL) <> (student_id IS NULL)), ADD CONSTRAINT ical_feeds_student_kind CHECK (student_id IS NULL OR kind = 'STUDENT');
		CREATE FUNCTION ical_feeds_follow_account() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END';
		CREATE TRIGGER ical_feeds_follow_account AFTER UPDATE OF user_id ON students FOR EACH ROW EXECUTE FUNCTION ical_feeds_follow_account();
		INSERT INTO ical_feeds (user_id, kind, token_hash, created_at) SELECT user_id, 'FAMILY', decode(repeat('01', 32), 'hex'), '2026-09-21 10:00+02' FROM users WHERE email = 'mirjam@example.ch';
		INSERT INTO ical_feeds (student_id, kind, token_hash, created_at) SELECT student_id, 'STUDENT', decode(repeat('02', 32), 'hex'), '2026-09-21 10:00+02' FROM students WHERE first_name = 'Leo';
		DELETE FROM notifications;
		INSERT INTO notifications (user_id, kind, category, payload, subject_kind, subject_id, created_at, mail_state)
		SELECT user_id, k, 'core.account', '', 'ACCOUNT', user_id, '2026-09-21 10:00+02', 'PORTAL'
		FROM users, unnest(ARRAY['core.calendar_renewed', 'core.student_calendar_renewed', 'core.language_off']) k WHERE email = 'mirjam@example.ch'`, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	sql, err := migrations.FS.ReadFile("0735_core_own_calendar_links.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(sql), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := pool.QueryRow(ctx, `SELECT (SELECT string_agg(f.kind || ' ' || u.first_name, ', ') FROM ical_feeds f JOIN users u USING (user_id)) || '; ' || (SELECT string_agg(kind, ', ') FROM notifications)`).Scan(&got); err != nil || got != "FAMILY Mirjam; core.language_off" {
		t.Errorf("%q %v", got, err)
	}
}
