package seed_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/seed/seedtest"
)

// UJ-11.S5: the demo has a persona with two views, and a second reset has him once (run by TestReset_whatVisitorsDidGoes).
func checkTwoRoles(t *testing.T, pool *pgxpool.Pool) (again func(t *testing.T)) {
	t.Helper()
	check := func(t *testing.T) {
		t.Helper()
		if got := scalar[int32](t, pool, `SELECT u.roles FROM users u JOIN demo_personas d USING (user_id) WHERE d.persona = 'UP-04'`); got != int32(authz.RoleTeacher|authz.RoleGuardian) {
			t.Fatalf("his roles: %d", got)
		}
		if got := scalar[string](t, pool, `
			SELECT string_agg(st.first_name || ' ' || st.last_name || ', ' || c.name, ';') FROM demo_personas d JOIN guardians g USING (user_id)
			JOIN student_guardians sg USING (guardian_id) JOIN students st USING (student_id) JOIN `+seedtest.OfThisYear+` e USING (student_id) JOIN classes c USING (class_id)
			WHERE d.persona = 'UP-04'`); got != seed.TwoRolesName+" Meier, Basisstufe" {
			t.Fatalf("his children: %s", got)
		}
	}
	check(t)
	return check
}

// The reset after a recovery and an exit in every state, also of a tester's persona: nothing of them is left, and no plan runs later
// (run by TestReset_whatVisitorsDidGoes, whose next reset gives the persona to a tester, before the last day of the planned exit).
func visitExits(t *testing.T, pool *pgxpool.Pool) (gone func(t *testing.T)) {
	t.Helper()
	ctx := context.Background()
	for _, sql := range []string{
		`INSERT INTO staff_exits (user_id, last_day, successor_id, state, planned_by, planned_at, ended_at, row_version)
		 SELECT a.user_id, '2026-10-16', b.user_id, x.state, b.user_id, $1::timestamptz, CASE WHEN x.state = 'PLANNED' THEN NULL ELSE $1::timestamptz END, 1
		 FROM demo_personas a, demo_personas b, (VALUES ('PLANNED'), ('ENDED'), ('DONE'), ('LIFTED')) x(state) WHERE a.persona = 'UP-04' AND b.persona = 'UP-09'`,
		`INSERT INTO staff_exit_parts (exit_id, taker_id, kind, count, taken_at) SELECT exit_id, successor_id, 'classes', 1, $1 FROM staff_exits WHERE state = 'DONE'`,
		`INSERT INTO recovery_requests (user_id, opened_by, opened_at, reason) SELECT a.user_id, b.user_id, $1, 'geprüft' FROM demo_personas a, demo_personas b
		 WHERE a.persona = 'UP-04' AND b.persona = 'UP-12'`,
		`UPDATE users SET roles = 0, status = 'LOCKED', status_before_lock = 'ACTIVE' WHERE user_id = (SELECT user_id FROM demo_personas WHERE persona = 'UP-04') AND $1::timestamptz IS NOT NULL`,
	} {
		if _, err := pool.Exec(ctx, sql, townsDay); err != nil {
			t.Fatal(err)
		}
	}
	return func(t *testing.T) {
		for _, table := range []string{"staff_exits", "staff_exit_parts", "recovery_requests"} {
			if n := scalar[int](t, pool, `SELECT count(*) FROM `+table); n != 0 {
				t.Errorf("%d rows of %s survived the reset", n, table)
			}
		}
		if got := scalar[string](t, pool, `SELECT status || ':' || (roles & 4) FROM users u JOIN demo_personas d USING (user_id) WHERE d.persona = 'UP-04'`); got != "ACTIVE:4" {
			t.Errorf("the persona: %s", got)
		}
	}
}
