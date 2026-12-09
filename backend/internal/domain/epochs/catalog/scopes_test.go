package catalog_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

func TestOfferingScopes(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	now := at(2026, time.October, 6, 9, 0)
	var student string
	if err := s.pool.QueryRow(ctx, `SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`).Scan(&student); err != nil {
		t.Fatal(err)
	}
	const offering = "00000000-0000-4000-8000-000000000001"
	if got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, false, ""); err != nil || !slices.Equal(got, []string{"school"}) {
		t.Errorf("released: %v %v", got, err)
	}
	if got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, true, ""); err != nil || got[0] != "office" {
		t.Errorf("draft: %v %v", got, err)
	}
	got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, false, student)
	if err != nil || slices.Contains(got, "school") || !slices.Contains(got, "office") {
		t.Errorf("personal: %v %v", got, err)
	}
	s.pool.Close()
	if _, err := catalog.OfferingScopes(ctx, s.pool, now, offering, true, ""); err == nil {
		t.Error("closed pool, teachers")
	}
	if _, err := catalog.CircleOf(ctx, s.pool, now, student); err == nil {
		t.Error("closed pool, circle")
	}
}
