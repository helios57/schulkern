package seed_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/papers"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-TECH-QA-012, REQ-CUST-GOV-086 (slices 9B.47, 9B.48): a demo begins with the start template of the migration, and has a document that is missing, one that waits, one that
// is not needed and one for the coach.
func TestWriteDemoDocuments(t *testing.T) {
	t.Parallel()
	pool, ctx := demoPool(t), context.Background()
	const template = `SELECT string_agg((to_jsonb(k) - 'kind_id')::text, E'\n' ORDER BY about, name) FROM document_kinds k`
	if got, want := one[string](t, pool, template), one[string](t, testfx.NewPool(t), template); got != want {
		t.Errorf("the demo begins with\n%s\nand a new school with\n%s", got, want)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	blobs, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer blobs.Close()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.WriteDemoDocuments(ctx, conn.Conn(), blobs, keys, townsDay); err != nil {
		t.Fatal(err)
	}
	if got := one[string](t, pool, `SELECT concat_ws(' ', (SELECT count(*) FROM student_documents), (SELECT count(*) FROM student_documents WHERE checked_at IS NULL),
		(SELECT count(*) FROM student_document_marks),
		(SELECT count(*) FROM staff_documents), (SELECT count(*) FROM staff_documents WHERE checked_at IS NULL))`); got != "5 1 1 5 1" {
		t.Errorf("the demo has %s documents, waiting and notes, and of the team", got)
	}
	leo := one[string](t, pool, `SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	all, err := documents.Children.OfEach(ctx, conn, keys, papers.Shelf, []string{leo})
	if err != nil || len(all[leo]) != 2 {
		t.Fatalf("Leo's documents: %+v, %v", all, err)
	}
	file, err := documents.Open(blobs, all[leo][0])
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
}
