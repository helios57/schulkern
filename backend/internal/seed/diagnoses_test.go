package seed_test

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// REQ-TECH-QA-012 (slice 9B.17): the demo has invented diagnoses with a document that opens and one that waits; written again they are the same ones, what
// a visitor filed is gone, and without keys there are none.
func TestWriteDemoDiagnoses(t *testing.T) {
	t.Parallel()
	pool, ctx := demoPool(t), context.Background()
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
	const counts = `SELECT concat_ws(' ', (SELECT count(*) FROM student_diagnoses), (SELECT count(*) FROM student_documents WHERE checked_at IS NULL), (SELECT count(*) FROM student_documents),
		(SELECT count(*) FROM consents WHERE purpose = 'DIAGNOSIS_TEAM'))`
	for range 2 {
		if err := seed.WriteDemoDiagnoses(ctx, conn.Conn(), blobs, keys, townsDay); err != nil {
			t.Fatal(err)
		}
		if got := one[string](t, pool, counts); got != "3 1 2 2" {
			t.Errorf("the demo has %s", got)
		}
	}
	leo := one[string](t, pool, `SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	all, err := documents.Children.OfEach(ctx, conn, keys, health.ShelfDiagnoses, []string{leo})
	if err != nil || len(all[leo]) != 1 {
		t.Fatalf("Leo's documents: %+v, %v", all, err)
	}
	file, err := documents.Open(blobs, all[leo][0])
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if data, err := io.ReadAll(file); err != nil || !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Errorf("the report: %d bytes, %v", len(data), err)
	}
	if err := seed.WriteDemoDiagnoses(ctx, conn.Conn(), blobs, nil, townsDay); err != nil {
		t.Fatal(err)
	}
	if got := one[string](t, pool, counts); got != "0 0 0 0" {
		t.Errorf("without keys the demo has %s", got)
	}
}
