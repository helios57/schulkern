package seed

// lastYearsClasses gives the school year before its classes and coaches, so that the class list and the coach list of a former year can be looked at
// (REQ-CUST-GOV-052, -053): the classes of today, each child one grade lower in a class of her town that had this grade, and about every third with another coach
// than now, the teacher of that class. The youngest came with the running year.
func (y *year) lastYearsClasses() error {
	if _, err := y.tx.Exec(y.ctx, `
		INSERT INTO classes (academic_year_id, name, site_id, class_teacher_user_id, from_import)
		SELECT b.academic_year_id, c.name, c.site_id, c.class_teacher_user_id, true
		FROM (SELECT academic_year_id, period FROM released_years ORDER BY period LIMIT 1) b, classes c WHERE c.academic_year_id <> b.academic_year_id`); err != nil {
		return err
	}
	_, err := y.tx.Exec(y.ctx, `
		WITH former AS (SELECT academic_year_id, period FROM released_years ORDER BY period LIMIT 1),
		child AS (SELECT DISTINCT ON (e.student_id) e.student_id, e.grade, e.coach_user_id, c.name, c.site_id FROM student_enrollments e JOIN classes c USING (class_id) ORDER BY e.student_id, e.active_period),
		numbered AS (SELECT child.*, row_number() OVER (ORDER BY s.last_name, s.first_name, s.student_id) AS n FROM child JOIN students s USING (student_id) WHERE child.grade > 0)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
		SELECT x.student_id, former.period, x.grade - 1, k.class_id, CASE WHEN x.n % 3 = 0 THEN coalesce(k.class_teacher_user_id, x.coach_user_id) ELSE x.coach_user_id END
		FROM numbered x CROSS JOIN former JOIN classes k ON k.academic_year_id = former.academic_year_id
		 AND k.name = coalesce((SELECT min(o.name) FROM child o WHERE o.grade = x.grade - 1 AND o.site_id IS NOT DISTINCT FROM x.site_id), x.name)`)
	return err
}
