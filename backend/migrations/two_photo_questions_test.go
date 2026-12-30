package migrations_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// The answers about photos of before 0734 (REQ-CUST-COMM-013, REQ-CUST-GOV-083; issue 586): a no to the class is a no inside the school, a yes to the class alone is
// no yes to more, and what a family said about the school and the public stays, with the text it was said to.
func TestTwoPhotoQuestions(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	if _, err := pool.Exec(ctx, `
		CREATE TABLE photo_audiences (reach text PRIMARY KEY, position smallint NOT NULL, name text NOT NULL, description text NOT NULL, offered boolean NOT NULL DEFAULT true, text_version integer NOT NULL DEFAULT 1);
		INSERT INTO photo_audiences (reach, position, name, description, text_version) VALUES ('CLASS', 1, 'Klasse', 'Familien und Lehrpersonen der eigenen Klasse', 1),
			('SCHOOL', 2, 'Schule', 'Alle Familien und Mitarbeitenden', 1), ('PUBLIC', 3, 'Öffentlich', 'Website und Instagram', 2);
		CREATE TABLE photo_consents (student_id uuid NOT NULL REFERENCES students, reach text NOT NULL REFERENCES photo_audiences, user_id uuid NOT NULL REFERENCES users, granted boolean NOT NULL,
			text_version integer NOT NULL, decided_at timestamptz NOT NULL, entered_by uuid, note text, PRIMARY KEY (student_id, reach, user_id));
		DELETE FROM permission_topics;
		ALTER TABLE permission_topics DROP CONSTRAINT permission_topics_reach_check, DROP CONSTRAINT permission_topics_check, ALTER COLUMN name DROP NOT NULL, ALTER COLUMN description DROP NOT NULL,
			ADD CONSTRAINT permission_topics_reach_fkey FOREIGN KEY (reach) REFERENCES photo_audiences, ADD CONSTRAINT permission_topics_check CHECK ((reach IS NULL) = (name IS NOT NULL));
		INSERT INTO permission_topics (reach, position) SELECT reach, position FROM photo_audiences;
		CREATE VIEW permission_texts AS SELECT topic_id FROM permission_topics;
		CREATE VIEW permission_held AS SELECT topic_id FROM permission_topics;
		CREATE FUNCTION photo_reach(uuid, uuid, date) RETURNS text LANGUAGE sql AS 'SELECT NULL::text';

		UPDATE student_guardians SET consent_authority = true;
		-- Sandra and Reto about Mael, Mirjam about Leo and Norah: held answers, waiting ones, and Norah's own.
		INSERT INTO photo_consents (student_id, reach, user_id, granted, text_version, decided_at, note)
		SELECT s.student_id, x.reach, u.user_id, x.yes, x.version, '2026-09-22 10:00+02', x.note
		FROM (VALUES ('Mael', 'sandra', 'CLASS', false, 1, 'Ordner 3'), ('Mael', 'sandra', 'SCHOOL', true, 1, NULL), ('Mael', 'reto', 'SCHOOL', true, 1, NULL), ('Mael', 'reto', 'PUBLIC', true, 2, NULL),
			('Leo', 'mirjam', 'CLASS', true, 1, NULL), ('Leo', 'mirjam', 'PUBLIC', true, 1, NULL)) x (child, who, reach, yes, version, note)
		JOIN students s ON s.first_name = x.child JOIN users u ON u.email = x.who || '@example.ch';
		INSERT INTO permission_requests (topic_id, student_id, user_id, choice, text_version, asked_at)
		SELECT t.topic_id, s.student_id, u.user_id, x.choice, 1, '2026-09-23 10:00+02'
		FROM (VALUES ('Mael', 'sandra', 'SCHOOL', 1), ('Mael', 'reto', 'CLASS', 0), ('Norah', 'mirjam', 'CLASS', 1)) x (child, who, reach, choice)
		JOIN students s ON s.first_name = x.child JOIN users u ON u.email = x.who || '@example.ch' JOIN permission_topics t ON t.reach = x.reach;
		INSERT INTO permission_answers (topic_id, student_id, choice, text_version, decided_at)
		SELECT t.topic_id, s.student_id, 0, 1, '2026-09-22 10:00+02' FROM students s, permission_topics t WHERE s.first_name = 'Norah' AND t.reach = 'CLASS';
		INSERT INTO permission_levels (topic_id, level_id, asked, child_answers)
		SELECT t.topic_id, l.level_id, t.reach = 'CLASS', t.reach = 'SCHOOL' FROM permission_topics t, (SELECT level_id FROM school_levels ORDER BY level_id LIMIT 1) l WHERE t.reach IN ('CLASS', 'SCHOOL');

		DELETE FROM child_lists;
		INSERT INTO child_lists (list_id, title, narrowed) SELECT x.id::uuid, x.title, '{permissions.class}' FROM (VALUES ('00000000-0000-4000-8000-000000000001', 'Beide'), ('00000000-0000-4000-8000-000000000002', 'Klasse')) x (id, title);
		INSERT INTO child_list_columns (list_id, place, field_key) VALUES ('00000000-0000-4000-8000-000000000001', 0, 'permissions.class'), ('00000000-0000-4000-8000-000000000001', 1, 'permissions.school'),
			('00000000-0000-4000-8000-000000000002', 0, 'permissions.class');

		DELETE FROM notifications;
		INSERT INTO notifications (user_id, kind, category, payload, subject_kind, subject_id, created_at, mail_state)
		SELECT user_id, k, 'comm.consents', '', 'ACCOUNT', user_id, '2026-09-21 10:00+02', 'PORTAL'
		FROM users, unnest(ARRAY['comm.photo_consent_revoked', 'comm.photo_consent_decided', 'comm.photo_consent_again', 'comm.photo_takedown']) k WHERE email = 'sandra@example.ch';
		DELETE FROM background_jobs;
		INSERT INTO comm_sendings (kind, related_id, params, created_at) SELECT k, uuidv7(), '', '2026-09-21 10:00+02' FROM unnest(ARRAY['comm.photo_consent_again', 'comm.published']) k;
		INSERT INTO background_jobs (feature, kind, payload, idempotency_key, status, run_at, created_at)
		SELECT 'comm', 'comm.send', '', 'comm.send:' || sending_id, 'QUEUED', created_at, created_at FROM comm_sendings`, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	sql, err := migrations.FS.ReadFile("0734_core_two_photo_questions.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(sql), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	const said = `SELECT string_agg(s.first_name || ' ' || coalesce(u.first_name, 'herself') || ' ' || t.reach || ' ' || a.choice, ', ' ORDER BY s.first_name, u.first_name, t.reach) FROM `
	const by = ` a JOIN students s USING (student_id) JOIN permission_topics t USING (topic_id) LEFT JOIN users u ON u.user_id = a.user_id`
	for _, c := range [][2]string{
		{`SELECT string_agg(concat_ws('|', reach, name, description, text_version), ' ' ORDER BY position) FROM permission_topics`,
			"SCHOOL|Schule|Alle Familien und Mitarbeitenden|1 PUBLIC|Öffentlich|Website und Instagram|2"},
		{said + `permission_answers` + by, "Leo Mirjam PUBLIC 1, Mael Reto PUBLIC 1, Mael Reto SCHOOL 1, Mael Sandra SCHOOL 0, Norah herself SCHOOL 0"},
		{`SELECT note FROM permission_answers WHERE note IS NOT NULL`, "Ordner 3"},
		{said + `permission_requests` + by, "Mael Reto SCHOOL 0"},
		{`SELECT string_agg(coalesce(photo_consent(student_id, r, '2026-09-23')::text, 'open'), ' ' ORDER BY first_name, r) FROM students, unnest(ARRAY['SCHOOL', 'PUBLIC']) r WHERE first_name IN ('Leo', 'Mael')`, "open open true false"},
		{`SELECT string_agg(asked || ' ' || child_answers, ', ') FROM permission_levels JOIN permission_topics USING (topic_id) WHERE reach = 'SCHOOL' AND child_answers`, "true true"},
		{`SELECT string_agg(title || ' ' || c.place || ' ' || field_key || ' ' || narrowed::text, ', ' ORDER BY title, c.place) FROM child_lists JOIN child_list_columns c USING (list_id)`,
			"Beide 1 permissions.school {permissions.school}, Klasse 0 permissions.school {permissions.school}"},
		{`SELECT string_agg(kind, ' ') FROM notifications`, "comm.photo_takedown"},
		{`SELECT string_agg(s.kind, ' ') FROM comm_sendings s JOIN background_jobs j ON j.idempotency_key = 'comm.send:' || s.sending_id`, "comm.published"},
		{`SELECT count(*)::text FROM background_jobs`, "1"},
	} {
		var got string
		if err := pool.QueryRow(ctx, c[0]).Scan(&got); err != nil || got != c[1] {
			t.Errorf("%s: %q %v, want %q", c[0], got, err, c[1])
		}
	}
}

// Where no family has said yes, the texts of the program take the place of its old ones.
func TestTwoPhotoQuestions_newSchool(t *testing.T) {
	var got string
	if err := testfx.NewPool(t).QueryRow(context.Background(), `SELECT string_agg(name, ', ' ORDER BY position) FROM permission_topics WHERE reach IS NOT NULL`).Scan(&got); err != nil || got != "Schulintern, Öffentlich" {
		t.Errorf("%q %v", got, err)
	}
}
