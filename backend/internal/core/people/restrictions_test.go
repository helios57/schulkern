package people_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-SAFE-012: a guardian whom a pickup restriction names is told nothing on its days, from the first to the last; the others are.
func TestRestrictions_whoIsInformed(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	var mael, reto string
	if err := pool.QueryRow(ctx, `SELECT student_id::text, (SELECT user_id::text FROM users WHERE email = 'reto@example.ch') FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`).Scan(&mael, &reto); err != nil {
		t.Fatal(err)
	}
	day := func(d int) time.Time { return time.Date(2027, 1, d, 0, 0, 0, 0, time.UTC) }
	names := func(d int) string {
		t.Helper()
		list, err := people.InformedGuardians(ctx, pool, day(d), people.On(day(d)), mael)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, g := range people.WithCustody(list) {
			out = append(out, g.Name)
		}
		if len(people.UserIDs(list)) != len(out) {
			t.Errorf("day %d: %v", d, list)
		}
		return strings.Join(out, ", ")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 2027-1', '[2027-01-12,2027-01-14)', '2027-01-11' FROM guardians WHERE user_id = $2::uuid`, mael, reto); err != nil {
		t.Fatal(err)
	}
	for d, want := range map[int]string{11: "Reto Wyss, Sandra Wyss", 12: "Sandra Wyss", 13: "Sandra Wyss", 14: "Reto Wyss, Sandra Wyss"} {
		if got := names(d); got != want {
			t.Errorf("on the %d: %q, want %q", d, got, want)
		}
		held, err := people.RestrictedFor(ctx, pool, people.On(day(d)), reto)
		if err != nil || held[mael] != (want == "Sandra Wyss") {
			t.Errorf("on the %d: %v, %v", d, held, err)
		}
	}
	// What concerns several days counts them all, also a restriction that begins later.
	for _, c := range []struct {
		days people.Days
		want int
	}{{people.Days{From: day(11)}, 1}, {people.Days{From: day(11), To: day(12)}, 2}, {people.Days{From: day(11), To: day(13)}, 1}, {people.Days{From: day(14)}, 2}} {
		if list, err := people.InformedGuardians(ctx, pool, day(11), c.days, mael); err != nil || len(list) != c.want {
			t.Errorf("%v: %v, %v", c.days, list, err)
		}
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := people.InformedGuardians(gone, pool, day(12), people.On(day(12)), mael); err == nil {
		t.Error("the guardians without a database")
	}
	if _, err := people.RestrictedFor(gone, pool, people.On(day(12)), reto); err == nil {
		t.Error("the restrictions without a database")
	}
}
