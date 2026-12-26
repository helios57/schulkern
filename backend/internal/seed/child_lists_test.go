package seed_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/seed"
)

// REQ-TECH-QA-012 (slice 9B.21): the demo has the start templates, two of its own topics and a list of the teacher; written again they are the same.
func TestWriteDemoChildLists(t *testing.T) {
	t.Parallel()
	pool, ctx := demoPool(t), context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if err := seed.WriteDemoFamilyForm(ctx, conn.Conn(), nil, townsDay); err != nil {
		t.Fatal(err)
	}
	if err := seed.WriteDemoPermissions(ctx, conn.Conn(), townsDay); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := seed.WriteDemoChildLists(ctx, conn.Conn(), townsDay); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := pool.QueryRow(ctx, `SELECT string_agg(x, ', ' ORDER BY x COLLATE "C") FROM (SELECT l.title || CASE WHEN l.owner_id IS NULL THEN '' ELSE ' (own)' END || ' ' || count(*) || ' ' || count(*) FILTER (WHERE c.filter <> '{}') AS x
			FROM child_lists l JOIN child_list_columns c USING (list_id) GROUP BY l.list_id) y`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := "Ausflug am Mittwoch (own) 3 1, Fotos und Videos 3 0, GA oder Halbtax 1 0, Geburtstage 1 0, Handy oder Laptop einziehen 2 0, Klassenliste 3 0, Mein Coach 1 0, Mittags ins Dorf 2 1"; got != want {
			t.Errorf("the lists: %s", got)
		}
	}
}
