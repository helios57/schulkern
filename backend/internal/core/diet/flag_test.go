package diet_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The safety flag says that there is a life-threatening allergy, never which, and is there once until it is closed (REQ-CUST-GOV-004).
func TestSafetyFlag(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx, now := context.Background(), time.Date(2026, 11, 18, 11, 1, 0, 0, time.UTC)
	var mia, mirjam string
	if err := pool.QueryRow(ctx, `SELECT (SELECT student_id::text FROM students WHERE first_name = 'Mia'), (SELECT user_id::text FROM users WHERE first_name = 'Mirjam')`).Scan(&mia, &mirjam); err != nil {
		t.Fatal(err)
	}
	flagged := func() bool {
		t.Helper()
		got, err := diet.Flagged(ctx, pool, []string{mia})
		if err != nil {
			t.Fatal(err)
		}
		return got[mia]
	}
	if err := diet.Replace(ctx, pool, now, mia, []diet.Tag{{Allergen: diet.Milk}, {Allergen: diet.Peanuts, LifeThreatening: true}}); err != nil {
		t.Fatal(err)
	}
	if err := diet.Replace(ctx, pool, now, mia, []diet.Tag{{Allergen: diet.Peanuts}}); err != nil {
		t.Fatal(err)
	}
	if got, err := diet.Consented(ctx, pool, []string{mia}); err != nil || len(got[mia]) != 1 || got[mia][0] != (diet.Tag{Allergen: diet.Peanuts}) {
		t.Fatalf("the tags after a change: %v, %v", got, err)
	}
	if err := diet.Replace(ctx, pool, now, mia, []diet.Tag{{Allergen: 15}}); err == nil {
		t.Error("an unknown group is stored")
	}
	if err := diet.Clear(ctx, pool, mia); err != nil || flagged() {
		t.Fatalf("cleared: %v, flagged %t", err, flagged())
	}
	for range 2 {
		if err := diet.OpenFlag(ctx, pool, now, mia, mirjam); err != nil {
			t.Fatal(err)
		}
	}
	if !flagged() {
		t.Error("the flag is not open")
	}
	if err := diet.CloseFlag(ctx, pool, now.Add(time.Hour), mia, mirjam, true); err != nil || flagged() {
		t.Errorf("closed: %v, flagged %t", err, flagged())
	}
	if err := diet.CloseFlag(ctx, pool, now, mia, mirjam, false); !errors.Is(err, diet.ErrNoFlag) {
		t.Errorf("closed twice: %v", err)
	}
	pool.Close()
	if err := diet.Replace(ctx, pool, now, mia, nil); err == nil {
		t.Error("Replace hides a database error")
	}
	if _, err := diet.Flagged(ctx, pool, []string{mia}); err == nil {
		t.Error("Flagged hides a database error")
	}
	if err := diet.OpenFlag(ctx, pool, now, mia, mirjam); err == nil {
		t.Error("OpenFlag hides a database error")
	}
	if err := diet.CloseFlag(ctx, pool, now, mia, mirjam, false); err == nil || errors.Is(err, diet.ErrNoFlag) {
		t.Errorf("CloseFlag hides a database error: %v", err)
	}
}
