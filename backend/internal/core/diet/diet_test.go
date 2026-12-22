package diet_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Only tags with a consent that stands are read (DATA-MODEL §2; REQ-CUST-OPS-005).
func TestTags_needAConsentThatStands(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx, now := context.Background(), time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	var mia, tim string
	if err := pool.QueryRow(ctx, `SELECT (SELECT student_id::text FROM students WHERE first_name = 'Mia'), (SELECT student_id::text FROM students WHERE first_name = 'Tim')`).Scan(&mia, &tim); err != nil {
		t.Fatal(err)
	}
	read := func() map[string][]diet.Tag {
		t.Helper()
		got, err := diet.Consented(ctx, pool, []string{mia, tim})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, tag := range []diet.Tag{{Allergen: diet.Milk}, {Allergen: diet.Peanuts, LifeThreatening: true}} {
		if err := diet.Set(ctx, pool, now, mia, tag); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO student_diet_tags (student_id, allergen, created_at) VALUES ($1::uuid, 1, $2)`, tim, now); err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got) != 1 || len(got[mia]) != 2 || got[mia][0] != (diet.Tag{Allergen: diet.Peanuts, LifeThreatening: true}) || got[mia][1].LifeThreatening {
		t.Errorf("with Mia's consent and without Tim's: %v", got)
	}
	if err := diet.Revoke(ctx, pool, now, mia); err != nil || len(read()) != 0 {
		t.Errorf("after the consent was withdrawn: %v, %v", read(), err)
	}
	// Mia's peanuts are life-threatening, Tim's tag never had a consent.
	if got, err := diet.Flagged(ctx, pool, []string{mia, tim}); err != nil || len(got) != 1 || !got[mia] {
		t.Errorf("flagged: %v, %v", got, err)
	}
	if err := diet.Set(ctx, pool, now, mia, diet.Tag{Allergen: diet.Milk}); err != nil || len(read()[mia]) != 1 {
		t.Errorf("a new consent: %v, %v", read(), err)
	}
	for _, a := range []diet.Allergen{0, 15} {
		if err := diet.Set(ctx, pool, now, mia, diet.Tag{Allergen: a}); err == nil {
			t.Errorf("group %d is stored", a)
		}
	}
	pool.Close()
	if err := diet.Set(ctx, pool, now, mia, diet.Tag{Allergen: diet.Milk}); err == nil {
		t.Error("Set hides a database error")
	}
	if err := diet.Revoke(ctx, pool, now, mia); err == nil {
		t.Error("Revoke hides a database error")
	}
	if _, err := diet.Consented(ctx, pool, []string{mia}); err == nil {
		t.Error("Consented hides a database error")
	}
	if _, err := diet.Flagged(ctx, pool, []string{mia}); err == nil {
		t.Error("Flagged hides a database error")
	}
}
