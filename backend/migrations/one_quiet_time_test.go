package migrations_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// The messages of before 0732 (REQ-CUST-COMM-004, -014; issue 586): the quiet hours of the school stay, those of one teacher go; what waited for or reached a
// stand-in is the teacher's, the automatic answers go with the jobs and notices of the absences.
func TestOneQuietTime(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	if _, err := pool.Exec(ctx, `
		ALTER TABLE comm_settings DROP COLUMN quiet_from, DROP COLUMN quiet_until, DROP COLUMN quiet_weekend;
		CREATE SEQUENCE quiet_hours_version;
		CREATE TABLE quiet_hours (user_id uuid, starts_at time, ends_at time, weekend boolean NOT NULL);
		CREATE SEQUENCE out_of_office_version;
		CREATE TABLE out_of_office (absence_id uuid PRIMARY KEY);
		CREATE TABLE auto_replies (locale text PRIMARY KEY);
		ALTER TABLE messages ADD COLUMN automatic boolean NOT NULL DEFAULT false, ADD COLUMN absence_id uuid REFERENCES out_of_office (absence_id),
			ADD COLUMN for_user_id uuid REFERENCES users (user_id);
		ALTER TABLE message_deliveries ADD COLUMN seat_user_id uuid NOT NULL REFERENCES users (user_id), ADD COLUMN waits boolean NOT NULL DEFAULT false,
			DROP CONSTRAINT message_deliveries_pkey, ADD PRIMARY KEY (message_id, seat_user_id);
		DELETE FROM threads;
		DELETE FROM background_jobs;
		DELETE FROM notifications;
		INSERT INTO quiet_hours SELECT user_id, '20:00'::time, '06:00'::time, false FROM users WHERE email = 'lukas.meier@example.ch' UNION ALL SELECT NULL, '18:00', '07:00', true;
		INSERT INTO threads (student_id, family_user_id, kind, topic, created_at)
		SELECT (SELECT student_id FROM students LIMIT 1), user_id, 'TEACHER', 'Lesen', '2026-11-09 08:00+01' FROM users WHERE email = 'mirjam@example.ch';
		INSERT INTO messages (thread_id, author_user_id, from_family, body, sent_at, automatic)
		SELECT thread_id, family_user_id, true, m.body, '2026-11-09 20:00+01', m.automatic FROM threads, (VALUES ('Hallo', false), ('Ich bin abwesend.', true)) m (body, automatic);
		-- One place of the teacher, on which a colleague reads, who reads on her own as well.
		INSERT INTO message_deliveries (message_id, seat_user_id, user_id, deliver_at, waits)
		SELECT m.message_id, u.user_id, d.user_id, '2026-11-10 07:30+01', false FROM messages m, users d, users u
		WHERE d.email = 'ruth.ammann@example.ch' AND u.email IN ('ruth.ammann@example.ch', 'lukas.meier@example.ch');
		INSERT INTO background_jobs (feature, kind, payload, status, run_at, created_at)
		SELECT 'comm', k, '', 'QUEUED', '2026-11-10 07:30+01', '2026-11-09 08:00+01' FROM unnest(ARRAY['comm.absence', 'comm.deliver']) k;
		INSERT INTO notifications (user_id, kind, category, payload, subject_kind, subject_id, created_at, mail_state)
		SELECT user_id, k, 'comm.messages', '', 'ACCOUNT', user_id, '2026-11-09 08:00+01', 'PORTAL' FROM users, unnest(ARRAY['comm.stand_in', 'comm.message_for', 'comm.quiet_hours']) k
		WHERE email = 'ruth.ammann@example.ch'`, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	sql, err := migrations.FS.ReadFile("0732_comm_one_quiet_time.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(sql), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{
		{`SELECT to_char(quiet_from, 'HH24:MI') || '-' || to_char(quiet_until, 'HH24:MI') || ' ' || quiet_weekend FROM comm_settings`, "18:00-07:00 true"},
		{`SELECT string_agg(body, ', ') FROM messages`, "Hallo"},
		{`SELECT string_agg(u.first_name, ', ' ORDER BY u.first_name) FROM message_deliveries JOIN users u USING (user_id)`, "Lukas, Ruth"},
		{`SELECT string_agg(kind, ', ') FROM background_jobs`, "comm.deliver"},
		{`SELECT string_agg(kind, ', ') FROM notifications`, "comm.quiet_hours"},
	} {
		var got string
		if err := pool.QueryRow(ctx, c[0]).Scan(&got); err != nil || got != c[1] {
			t.Errorf("%s: %q %v, want %q", c[0], got, err, c[1])
		}
	}
}
