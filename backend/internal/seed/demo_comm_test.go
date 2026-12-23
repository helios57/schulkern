package seed_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-TECH-QA-012: the reset clears what visitors did in the communication (feature comm): announcements with their files, slots,
// sendings and the settings. The personas keep their accounts, so nothing of it goes by itself.
func TestReset_theCommunicationOfAVisitorGoes(t *testing.T) {
	t.Parallel()
	pool, ctx := testfx.NewPool(t), context.Background()
	resetAt(t, pool, townsDay)
	blobs, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer blobs.Close()
	key, err := blobs.Put([]byte("%PDF-1.4 von Besuchern"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := blobs.Put([]byte("%PDF-1.4 von Besuchern, in einer Nachricht"))
	if err != nil {
		t.Fatal(err)
	}
	settings := `SELECT (to_jsonb(s) - 'row_version')::text || (SELECT jsonb_agg(a ORDER BY position)::text FROM photo_audiences a) || (SELECT jsonb_agg(to_jsonb(q) - 'row_version')::text FROM quiet_hours q) FROM comm_settings s`
	before := scalar[string](t, pool, settings)
	for _, sql := range []string{
		`INSERT INTO announcements (kind, title, author_user_id, audience_kind, created_at, updated_at) SELECT 'LETTER', 'Brief', user_id, 'SCHOOL', now(), now() FROM demo_personas LIMIT 1`,
		`INSERT INTO announcement_attachments (announcement_id, file_name, content_type, size_bytes, sha256, uploaded_by, uploaded_at)
			SELECT announcement_id, 'a.pdf', 'application/pdf', 22, '` + key + `', author_user_id, now() FROM announcements`,
		`INSERT INTO comm_sendings (kind, related_id, params, created_at) SELECT 'comm.published', announcement_id, '', now() FROM announcements`,
		`INSERT INTO conference_series (teacher_user_id, audience_kind, day, minutes, separate_parents, created_at) SELECT user_id, 'COACHEES', '2026-10-07', 30, true, now() FROM demo_personas LIMIT 1`,
		`UPDATE comm_settings SET attachment_types = '{image/png}', attachment_max_mb = 1, separate_conferences = false, phone_list = false, phone_list_per = 'CLASS', phone_list_entries = 5`,
		`UPDATE photo_audiences SET name = 'x ' || reach, description = '', offered = false`,
		`INSERT INTO photo_tags (attachment_id, student_id) SELECT attachment_id, (SELECT student_id FROM students LIMIT 1) FROM announcement_attachments`,
		`INSERT INTO phone_list_consents (guardian_id, student_id, kind, number, text_version, granted_on) SELECT guardian_id, student_id, 'MOBILE', '+41790001122', 1, '2026-10-05' FROM student_guardians LIMIT 1`,
		`INSERT INTO photo_consents (student_id, reach, user_id, granted, text_version, decided_at) SELECT student_id, 'CLASS', (SELECT user_id FROM demo_personas LIMIT 1), true, 1, now() FROM students LIMIT 1`,
		`INSERT INTO photo_takedowns (student_id, asked_at) SELECT student_id, now() FROM students LIMIT 1`,
		`INSERT INTO threads (student_id, family_user_id, kind, topic, created_at) SELECT (SELECT student_id FROM students LIMIT 1), user_id, 'TEACHER', 'Lesen', now() FROM demo_personas LIMIT 1`,
		`INSERT INTO thread_participants (thread_id, user_id, leads) SELECT thread_id, family_user_id, true FROM threads`,
		`INSERT INTO messages (thread_id, author_user_id, from_family, body, sent_at) SELECT thread_id, family_user_id, true, 'Hallo', now() FROM threads`,
		`INSERT INTO message_deliveries (message_id, seat_user_id, user_id, deliver_at) SELECT message_id, author_user_id, author_user_id, now() FROM messages`,
		`INSERT INTO thread_reads (thread_id, user_id, read_to, message) SELECT thread_id, author_user_id, now(), message_id FROM messages`,
		`INSERT INTO message_attachments (message_id, file_name, content_type, size_bytes, sha256, uploaded_by, uploaded_at)
			SELECT message_id, 'b.pdf', 'application/pdf', 22, '` + second + `', author_user_id, now() FROM messages`,
		`INSERT INTO out_of_office (user_id, period, starts_at, delegate_user_id) SELECT min(user_id::text)::uuid, '[2026-11-09,2026-11-13)', now(), max(user_id::text)::uuid FROM demo_personas`,
		`INSERT INTO quiet_hours (user_id, weekend) SELECT user_id, false FROM demo_personas LIMIT 1`,
		`INSERT INTO consent_answers (announcement_id, student_id, user_id, agrees, version, answered_at) SELECT announcement_id, (SELECT student_id FROM students LIMIT 1), author_user_id, true, 1, now() FROM announcements`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	reset := func(at time.Time) {
		t.Helper()
		if err := seed.Reset(ctx, conn, blobs, at, nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	reset(townsDay)
	for _, table := range []string{"announcements", "announcement_attachments", "comm_sendings", "conference_series", "photo_consents", "photo_takedowns", "consent_answers", "phone_list_consents",
		"threads", "messages", "message_attachments", "message_deliveries", "thread_reads", "out_of_office"} {
		if n := scalar[int](t, pool, `SELECT count(*)::int FROM `+table); n != 0 {
			t.Errorf("%s: %d rows after the reset", table, n)
		}
	}
	if after := scalar[string](t, pool, settings); after != before {
		t.Errorf("the settings after the reset: %s, want %s", after, before)
	}
	if _, err := blobs.Get(key); err != nil {
		t.Errorf("the file of a visitor goes at once: %v", err)
	}
	reset(townsDay.Add(blob.Grace))
	for _, k := range []string{key, second} {
		if _, err := blobs.Get(k); err != blob.ErrNotFound {
			t.Errorf("the file of a visitor some days later: %v", err)
		}
	}
}
