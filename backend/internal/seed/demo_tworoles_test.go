package seed_test

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-11.S5: the demo has a persona with two views, and a second reset has him once.
func TestDemo_twoRoles(t *testing.T) {
	pool := testfx.NewPool(t)
	for range 2 {
		resetAt(t, pool, townsDay)
		if got := scalar[int32](t, pool, `SELECT u.roles FROM users u JOIN demo_personas d USING (user_id) WHERE d.persona = 'UP-04'`); got != int32(authz.RoleTeacher|authz.RoleGuardian) {
			t.Fatalf("his roles: %d", got)
		}
		if got := scalar[string](t, pool, `
			SELECT string_agg(st.first_name || ' ' || st.last_name || ', ' || c.name, ';') FROM demo_personas d JOIN guardians g USING (user_id)
			JOIN student_guardians sg USING (guardian_id) JOIN students st USING (student_id) JOIN student_enrollments e USING (student_id) JOIN classes c USING (class_id)
			WHERE d.persona = 'UP-04'`); got != seed.TwoRolesName+" Meier, Basisstufe" {
			t.Fatalf("his children: %s", got)
		}
	}
}
