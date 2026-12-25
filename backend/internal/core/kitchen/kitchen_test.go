package kitchen_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/core/kitchen"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The kitchen hears of everything its list shows of a child, and of nothing else; the event names neither her nor what changed.
func TestWatch(t *testing.T) {
	t.Parallel()
	pool, ctx := testfx.NewPool(t), context.Background()
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	one := func(sql string, args ...any) (v string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	leo, nora := one(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`), one(`SELECT student_id::text FROM students WHERE first_name = 'Norah'`)
	if _, err := pool.Exec(ctx, `DELETE FROM student_diet_tags`); err != nil {
		t.Fatal(err)
	}
	sql := func(text string) func(pgx.Tx) error {
		return func(tx pgx.Tx) error { _, err := tx.Exec(ctx, text, leo); return err }
	}
	peanuts, milk := diet.Tag{Allergen: diet.Peanuts, LifeThreatening: true}, diet.Tag{Allergen: diet.Milk}
	replace := func(tags ...diet.Tag) func(pgx.Tx) error {
		return func(tx pgx.Tx) error { return diet.Replace(ctx, tx, now, leo, tags) }
	}
	for _, x := range []struct {
		name  string
		do    func(pgx.Tx) error
		hears bool
	}{
		{"a tag", replace(peanuts), true},
		{"the same tag saved again", replace(peanuts), false},
		{"another one", replace(peanuts, milk), true},
		{"no longer life-threatening", replace(diet.Tag{Allergen: diet.Peanuts}, milk), true},
		{"the consent is withdrawn", func(tx pgx.Tx) error { return diet.Revoke(ctx, tx, now, leo) }, true},
		{"the tags without a consent are deleted", replace(), false},
		{"a safety flag", func(tx pgx.Tx) error { return diet.OpenFlag(ctx, tx, now, leo, "") }, true},
		{"her first name", sql(`UPDATE students SET first_name = 'Leonard' WHERE student_id = $1::uuid`), true},
		{"her address for the sign-in", sql(`UPDATE students SET email = 'leo@example.ch' WHERE student_id = $1::uuid`), false},
		{"another class and coach", sql(`UPDATE student_enrollments SET grade = grade + 1, coach_user_id = NULL WHERE student_id = $1::uuid`), false},
		{"a class from today on, without a day between", sql(`WITH old AS (UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-18')
			WHERE student_id = $1::uuid AND active_period @> DATE '2026-11-18' RETURNING student_id) SELECT 1 FROM old`), true},
		{"after she left: a tag", replace(milk), false},
	} {
		before := one(`SELECT count(*)::text FROM domain_events`)
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return kitchen.Watch(ctx, tx, now, []string{leo, nora}, func() error { return x.do(tx) })
		}); err != nil {
			t.Fatalf("%s: %v", x.name, err)
		}
		want := "nothing"
		if x.hears {
			want = "{kitchen,care} " + kitchen.EventChanged + " 00000000-0000-0000-0000-000000000000 0"
		}
		got := one(`SELECT coalesce(string_agg(scopes::text || ' ' || type || ' ' || entity_id || ' ' || length(payload), ', '), 'nothing') FROM domain_events
			WHERE event_id IN (SELECT event_id FROM domain_events ORDER BY event_id OFFSET $1::text::int)`, before)
		if got != want {
			t.Errorf("%s: %q, want %q", x.name, got, want)
		}
	}
}

func TestWatch_failures(t *testing.T) {
	t.Parallel()
	pool, ctx := testfx.NewPool(t), context.Background()
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	var leo string
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name = 'Leo'`).Scan(&leo); err != nil {
		t.Fatal(err)
	}
	nothing := func() error { return nil }
	if err := kitchen.Watch(ctx, pool, now, []string{"x"}, nothing); err != nil {
		t.Errorf("no ID: %v", err)
	}
	if err := kitchen.Watch(ctx, pool, now, []string{leo}, func() error { return context.Canceled }); err != context.Canceled {
		t.Errorf("a change that failed: %v", err)
	}
	for _, table := range []string{"domain_events", "vital_interest_flags", "student_diet_tags", "student_enrollments"} {
		seen, err := kitchen.See(ctx, pool, now, leo)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE students SET first_name = first_name || 'x' WHERE student_id = $1::uuid`, leo); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `ALTER TABLE `+table+` RENAME TO gone`); err != nil {
			t.Fatal(err)
		}
		if err := seen.Tell(ctx, pool, now); err == nil {
			t.Errorf("without %s: no error", table)
		}
		if table != "domain_events" {
			if err := kitchen.Watch(ctx, pool, now, []string{leo}, nothing); err == nil {
				t.Errorf("without %s: no error before the change", table)
			}
		}
		if _, err := pool.Exec(ctx, `ALTER TABLE gone RENAME TO `+table); err != nil {
			t.Fatal(err)
		}
	}
}
