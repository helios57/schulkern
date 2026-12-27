package households_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/households"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// One letter for a household, one each for separated parents, none for whom an authority keeps from the child, and never one that names a child to somebody
// who may not read about her.
func TestOf(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	today := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var mael, leo string
	if err := pool.QueryRow(ctx, `SELECT (SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'), (SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller')`).Scan(&mael, &leo); err != nil {
		t.Fatal(err)
	}
	of := func(ids ...string) string {
		t.Helper()
		list, err := households.Of(ctx, pool, today, ids...)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, h := range list {
			var who []string
			for _, g := range h.Guardians {
				who = append(who, g.First)
			}
			line := strings.Join(who, "+") + "@" + h.Address.Town
			for id, name := range map[string]string{mael: "Mael", leo: "Leo"} {
				if h.Reads(id) {
					line += ":" + name
				}
			}
			out = append(out, line)
		}
		return strings.Join(out, " ")
	}
	exec(`UPDATE guardians SET household_id = NULL WHERE user_id IN (SELECT user_id FROM users WHERE last_name = 'Wyss')`)
	if got := of(mael); got != "Reto@:Mael Sandra@:Mael" {
		t.Errorf("separated: %s", got)
	}
	exec(`WITH h AS (INSERT INTO households (street, postal_code, town, country_code) VALUES ('Seeweg', '1700', 'Spielhausen', 'CH') RETURNING household_id)
		UPDATE guardians SET household_id = (SELECT household_id FROM h) WHERE user_id IN (SELECT user_id FROM users WHERE last_name = 'Wyss')`)
	if got := of(mael); got != "Reto+Sandra@Spielhausen:Mael" {
		t.Errorf("one household: %s", got)
	}
	// Sandra reads about Leo too: a letter about both is hers alone.
	exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, true, true, false, false, false, false, '[2026-01-01,)' FROM guardians JOIN users USING (user_id) WHERE first_name = 'Sandra' AND last_name = 'Wyss'`, leo)
	if got := of(mael, leo); !strings.Contains(got, "Reto@Spielhausen:Mael") || strings.Contains(got, "Reto+") {
		t.Errorf("who reads about other children: %s", got)
	}
	exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 1', '[2026-10-01,)', '2026-10-01' FROM guardians JOIN users USING (user_id) WHERE first_name = 'Reto' AND last_name = 'Wyss'`, mael)
	if got := of(mael); got != "Sandra@Spielhausen:Mael" {
		t.Errorf("a restriction: %s", got)
	}
	if got := of(); got != "" {
		t.Errorf("no child: %s", got)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := households.Of(gone, pool, today, mael); err == nil {
		t.Error("a query that fails is not an empty list")
	}
}
