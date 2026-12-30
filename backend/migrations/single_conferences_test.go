package migrations_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// The slots of before 0733 (REQ-CUST-COMM-006; issue 586): what is booked of a series for a class stays as an appointment of its own, with its room, its look of
// the morning and the time of the teacher; the free slots go with the series, and an appointment for one child stays as it is.
func TestSingleConferences(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	if _, err := pool.Exec(ctx, `
		ALTER TABLE conference_series ADD COLUMN audience_kind text NOT NULL, ADD COLUMN audience_name text NOT NULL DEFAULT '', ADD COLUMN audience_ids uuid[] NOT NULL DEFAULT '{}';
		ALTER TABLE conference_series_students ADD COLUMN offerings uuid[] NOT NULL DEFAULT '{}';
		ALTER TABLE comm_settings ADD COLUMN separate_conferences boolean NOT NULL DEFAULT true;
		DELETE FROM conference_series;
		DELETE FROM background_jobs;
		DELETE FROM notifications;
		INSERT INTO conference_series (series_id, teacher_user_id, audience_kind, day, room_id, minutes, separate_parents, created_at)
		SELECT x.id, u.user_id, x.kind, '2026-10-07', (SELECT room_id FROM rooms ORDER BY name LIMIT 1), 30, false, '2026-09-21 10:00+02'
		FROM users u, (VALUES ('00000000-0000-4000-8000-000000000001'::uuid, 'CLASSES'), ('00000000-0000-4000-8000-000000000002', 'GROUP')) x (id, kind) WHERE u.email = 'lukas.meier@example.ch';
		INSERT INTO conference_series_students (series_id, student_id) SELECT '00000000-0000-4000-8000-000000000001'::uuid, student_id FROM students
		UNION ALL SELECT '00000000-0000-4000-8000-000000000002'::uuid, student_id FROM students WHERE first_name = 'Mael';
		INSERT INTO conference_slots (series_id, teacher_user_id, period)
		SELECT c.series_id, c.teacher_user_id, tstzrange(x.at::timestamptz, x.at::timestamptz + interval '30 minutes')
		FROM conference_series c, (VALUES ('CLASSES', '2026-10-07 16:00+02'), ('CLASSES', '2026-10-07 16:30+02'), ('CLASSES', '2026-10-07 17:00+02'), ('GROUP', '2026-10-07 18:00+02')) x (kind, at)
		WHERE c.audience_kind = x.kind;
		INSERT INTO conference_bookings (slot_id, student_id, booked_at)
		SELECT s.slot_id, (SELECT student_id FROM students WHERE first_name = x.name), '2026-09-22 10:00+02'
		FROM (VALUES ('2026-10-07 16:00+02'::timestamptz, 'Leo'), ('2026-10-07 17:00+02', 'Mael')) x (at, name) JOIN conference_slots s ON lower(s.period) = x.at;
		INSERT INTO background_jobs (feature, kind, payload, idempotency_key, status, run_at, created_at)
		SELECT 'comm', 'comm.follow_conferences', '\x0a24'::bytea || convert_to(series_id::text, 'UTF8'), 'comm.follow_conferences:' || series_id || ':2026-09-23', 'QUEUED', '2026-09-23 05:00+02', '2026-09-22 05:00+02'
		FROM conference_series;
		INSERT INTO notifications (user_id, kind, category, payload, subject_kind, subject_id, related_id, created_at, mail_state)
		SELECT teacher_user_id, k, 'comm.conferences', '', 'ACCOUNT', teacher_user_id, series_id, '2026-09-21 10:00+02', 'PORTAL'
		FROM conference_series, unnest(ARRAY['comm.conferences_open', 'comm.conference_day_off', 'comm.conference_booked']) k`, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	sql, err := migrations.FS.ReadFile("0733_comm_single_conferences.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(sql), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	const own = ` FROM conference_series c JOIN conference_series_students x USING (series_id) JOIN students st USING (student_id) JOIN conference_slots s USING (series_id)
		LEFT JOIN conference_bookings b ON b.slot_id = s.slot_id AND b.student_id = x.student_id`
	for _, c := range [][2]string{
		{`SELECT string_agg(to_char(lower(s.period) AT TIME ZONE 'Europe/Zurich', 'HH24:MI') || ' ' || st.first_name || CASE WHEN b.booking_id IS NULL THEN ' free' ELSE '' END || CASE WHEN c.room_id IS NULL THEN ' ?' ELSE '' END, ', ' ORDER BY lower(s.period))` + own,
			"16:00 Leo, 17:00 Mael, 18:00 Mael free"},
		{`SELECT count(*)::text || ' of ' || count(DISTINCT slot_id) FROM conference_busy WHERE slot_id IS NOT NULL`, "3 of 3"},
		{`SELECT string_agg(to_char(lower(s.period) AT TIME ZONE 'Europe/Zurich', 'HH24:MI'), ', ' ORDER BY lower(s.period))` + own + ` JOIN background_jobs j ON convert_from(substring(j.payload FROM 3), 'UTF8') = c.series_id::text
			AND j.idempotency_key = 'comm.follow_conferences:' || c.series_id || ':2026-09-23'`, "16:00, 17:00, 18:00"},
		{`SELECT count(*)::text FROM background_jobs`, "3"},
		{`SELECT string_agg(kind, ', ' ORDER BY kind, related_id) FROM notifications`, "comm.conference_booked, comm.conference_booked, comm.conferences_open"},
	} {
		var got string
		if err := pool.QueryRow(ctx, c[0]).Scan(&got); err != nil || got != c[1] {
			t.Errorf("%s: %q %v, want %q", c[0], got, err, c[1])
		}
	}
}
