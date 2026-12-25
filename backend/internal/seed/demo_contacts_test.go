package seed_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// REQ-CUST-GOV-049 (run by TestReset_theDemoHoldsASchoolYear): the demo shows a telephone list worth looking at. Every guardian has a role and a mobile number,
// every child a home, and both towns have a child with a further contact person.
func checkContacts(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for what, sql := range map[string]string{
		"a guardian without a role":          `SELECT count(*) FROM student_guardians sg WHERE NOT EXISTS (SELECT 1 FROM guardian_roles r WHERE r.student_id = sg.student_id AND r.guardian_id = sg.guardian_id)`,
		"a guardian without a mobile number": `SELECT count(*) FROM guardians g WHERE NOT EXISTS (SELECT 1 FROM guardian_phones p WHERE p.guardian_id = g.guardian_id AND p.kind = 'MOBILE')`,
		"a guardian without an address":      `SELECT count(*) FROM guardians WHERE household_id IS NULL`,
		"two families in one household":      `SELECT count(*) FROM (SELECT 1 FROM guardians g JOIN users u USING (user_id) GROUP BY g.household_id HAVING count(DISTINCT u.last_name) > 1) x`,
		"a town without a further contact": `SELECT count(*) FROM sites s WHERE NOT EXISTS (SELECT 1 FROM emergency_contacts c JOIN student_enrollments e USING (student_id) JOIN classes k USING (class_id)
			WHERE coalesce(k.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)) = s.site_id)`,
		"a phone list without a number": `SELECT count(*) FROM (SELECT 1 FROM student_enrollments e JOIN classes c USING (class_id) LEFT JOIN phone_entries p USING (student_id)
			GROUP BY c.site_id HAVING count(p.entry_id) = 0) x`,
		"a list without its version": `SELECT count(*) FROM emergency_contacts c WHERE NOT EXISTS (SELECT 1 FROM emergency_contact_lists l WHERE l.student_id = c.student_id)`,
		"a former year without its lists": `SELECT count(*) FROM academic_years y WHERE year_released(y.academic_year_id) AND NOT EXISTS (SELECT 1 FROM classes c JOIN student_enrollments e USING (class_id)
			WHERE c.academic_year_id = y.academic_year_id AND e.coach_user_id IS NOT NULL)`,
		"nobody with another coach or class than now": `SELECT (count(*) FILTER (WHERE f.coach_user_id <> e.coach_user_id) < 5 OR count(*) FILTER (WHERE fc.name <> c.name) < 5)::int
			FROM student_enrollments f JOIN student_enrollments e ON e.student_id = f.student_id AND e.active_period >> f.active_period AND e.grade = f.grade + 1
			JOIN classes fc ON fc.class_id = f.class_id JOIN classes c ON c.class_id = e.class_id`,
		"parents of Mael in one home": `SELECT 2 - count(DISTINCT g.household_id) FROM guardians g JOIN users u USING (user_id) WHERE u.last_name = 'Wyss'`,
	} {
		if n := scalar[int](t, pool, sql); n != 0 {
			t.Errorf("%s: %d", what, n)
		}
	}
	if n := scalar[int](t, pool, `SELECT count(*) FROM contact_roles`); n != 5 {
		t.Errorf("%d roles", n)
	}
}
