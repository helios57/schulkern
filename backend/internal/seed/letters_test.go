package seed_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-TECH-QA-012, REQ-CUST-COMM-031 (slice 9B.49): a demo begins with the start templates of the migration, and has a signature, a trial child whose letter goes by post and a
// letter that Leo's parent has in Schulkern.
func TestWriteDemoLetters(t *testing.T) {
	t.Parallel()
	pool, ctx := demoPool(t), context.Background()
	const templates = `SELECT string_agg(concat_ws('|', name, locale, title, body), E'\n' ORDER BY name) FROM letter_templates JOIN letter_template_texts USING (template_id)`
	if got, want := one[string](t, pool, templates), one[string](t, testfx.NewPool(t), templates); got != want {
		t.Errorf("the demo begins with\n%s\nand a new school with\n%s", got, want)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.WriteDemoLetters(ctx, conn.Conn(), keys, townsDay); err != nil {
		t.Fatal(err)
	}
	if got := one[string](t, pool, `SELECT string_agg(concat_ws(' ', l.name, l.addressed_to, t.first_name, (SELECT count(*) FROM letter_recipients r WHERE r.letter_id = l.letter_id AND sent_at IS NOT NULL)), ', ' ORDER BY l.name)
		FROM letters l LEFT JOIN trial_children t USING (trial_child_id)`); got != "Schnupperbestätigung Eva und Jan Baumann Lina 0, Schulbestätigung Mirjam Keller 1" {
		t.Errorf("the letters: %s", got)
	}
	if got := one[string](t, pool, `SELECT (SELECT count(*) FROM communes) || ' ' || (SELECT count(DISTINCT student_id) FROM student_enrollments WHERE active_period @> $1::date AND student_id NOT IN (SELECT student_id FROM student_communes)) || ' '
		|| (SELECT count(*) FROM commune_preparations) || ' ' || (SELECT prepare_month FROM commune_settings)`, townsDay); got != "2 1 1 9" {
		t.Errorf("the communes, the children without one, the prepared years and the month: %s", got)
	}
	if got := one[int](t, pool, `SELECT count(*) FROM letter_signatures WHERE signature_sealed IS NOT NULL`); got != 1 {
		t.Errorf("%d signatures", got)
	}
	if got := one[string](t, pool, `SELECT (SELECT count(*) FROM notifications WHERE kind = 'documents.school_letter') || ' ' || (SELECT count(*) FROM background_jobs WHERE strpos(encode(payload, 'escape'), 'documents.school_letter') > 0)`); got != "1 0" {
		t.Errorf("the notices and the emails: %s", got)
	}
}
