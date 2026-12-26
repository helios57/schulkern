package seed_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/seed"
)

// REQ-TECH-QA-012 (slice 9B.20): the demo asks the oldest levels three things more and their children about photos too; some families have answered yes, some no,
// some not at all; a withdrawal and a permission wait for the office. Written again they are the same.
func TestWriteDemoPermissions(t *testing.T) {
	t.Parallel()
	pool, ctx := demoPool(t), context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	const holds = ` FROM students s CROSS JOIN permission_topics t WHERE permission_asked(t.topic_id, s.student_id, $1::date) AND permission_choice(t.topic_id, s.student_id, $1::date) `
	for range 2 {
		if err := seed.WriteDemoPermissions(ctx, conn.Conn(), townsDay); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct{ what, sql string }{
			{"three topics of the school", `SELECT count(*) = 3 AND $1::date IS NOT NULL FROM permission_topics WHERE reach IS NULL`},
			{"none of them is asked on every level", `SELECT count(DISTINCT level_id) BETWEEN 1 AND (SELECT count(*) FROM school_levels) - 1 AND $1::date IS NOT NULL FROM permission_levels JOIN permission_topics t USING (topic_id) WHERE asked AND t.reach IS NULL`},
			{"a no", `SELECT count(*) > 0` + holds + `= 0`},
			{"a yes", `SELECT count(*) > 0` + holds + `> 0`},
			{"nothing", `SELECT count(*) > 0` + holds + `IS NULL`},
			{"answers of children", `SELECT count(*) > 0 AND $1::date IS NOT NULL FROM permission_answers WHERE user_id IS NULL`},
			{"a withdrawal that waits", `SELECT count(*) = 1 FROM permission_requests r WHERE r.choice < permission_choice(r.topic_id, r.student_id, $1::date)`},
			{"a permission that waits", `SELECT count(*) = 1 FROM permission_requests r WHERE permission_choice(r.topic_id, r.student_id, $1::date) IS NULL`},
		} {
			var ok bool
			if err := pool.QueryRow(ctx, c.sql, townsDay.Format("2006-01-02")).Scan(&ok); err != nil || !ok {
				t.Errorf("%s: %v %v", c.what, ok, err)
			}
		}
	}
}
