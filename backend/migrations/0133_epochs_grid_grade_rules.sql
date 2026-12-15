-- 0133_epochs_grid_grade_rules: the grades that also see the offerings of a time grid, *Auch sichtbar für* (slice 2D.17;
-- REQ-CUST-ACAD-043; UJ-17.S79, E57, E58, E62, UJ-16.E27; ADR-24, ADR-27). One row per grid, grade and site: a student of
-- that grade whose class is at that site sees the grid's offerings as if they were unlocked for her, in every epoch
-- whose school year gives her that grade at that site (nothing is stored per student or school year, so a new school
-- year moves the students by itself). site_id is NULL for every site the grid covers; for a grid of one site the
-- service stores that site, and the visibility below also checks the grid's site, so a row left over after the grid
-- moved to another site never matches. The previous binary neither reads nor writes the table: it keeps the visibility
-- of 0127.

CREATE TABLE grid_grade_rules (
    grid_id uuid     NOT NULL REFERENCES time_grids (time_grid_id) ON DELETE CASCADE,
    grade   smallint NOT NULL CHECK (grade BETWEEN 0 AND 12),
    site_id uuid     REFERENCES sites (site_id) ON DELETE CASCADE,
    UNIQUE NULLS NOT DISTINCT (grid_id, grade, site_id)
);
COMMENT ON TABLE grid_grade_rules IS 'retention: OPERATIONAL';

-- The grade of a student on a day; NULL without an enrolment.
CREATE FUNCTION student_grade_on(p_student uuid, p_day date) RETURNS smallint LANGUAGE sql STABLE AS $$
    SELECT se.grade FROM student_enrollments se WHERE se.student_id = p_student AND se.active_period @> p_day
$$;

-- Whether the school's rule shows a grid to a student on a day: a rule for her grade at her class's site, and the grid
-- is not the default grid and covers her site.
CREATE FUNCTION student_grid_by_rule(p_student uuid, p_grid uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM grid_grade_rules r JOIN time_grids g ON g.time_grid_id = r.grid_id
        WHERE r.grid_id = p_grid AND NOT g.is_default AND r.grade = student_grade_on(p_student, p_day)
          AND (r.site_id IS NULL OR r.site_id = student_site_id(p_student, p_day))
          AND (g.site_id IS NULL OR g.site_id = student_site_id(p_student, p_day)))
$$;

-- Whether a student sees the offerings of a grid in a school year on a day: it is her own grid, it is unlocked for her
-- or the school's rule shows it to her grade.
CREATE FUNCTION student_sees_grid(p_student uuid, p_grid uuid, p_year uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT p_grid = student_grid_id(p_student, p_day)
        OR student_grid_unlocked(p_student, p_grid, p_year, p_day)
        OR student_grid_by_rule(p_student, p_grid, p_day)
$$;

-- Whether a student sees an offering (DATA-MODEL §4, REQ-CUST-ACAD-042, -043): as in 0127, and also an offering of a
-- grid the school's rule shows to her grade at her site in the school year of its epoch.
CREATE OR REPLACE FUNCTION student_sees_offering(p_student uuid, p_offering uuid, p_today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
        WHERE o.offering_id = p_offering
          AND (o.personal_for_student_id = p_student
               OR student_sees_grid(p_student, o.grid_id, e.academic_year_id,
                                    least(greatest(p_today, lower(e.active_period)), upper(e.active_period) - 1))
               OR EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
                          WHERE en.offering_id = o.offering_id AND pl.student_id = p_student
                            AND en.status NOT IN ('CANCELLED', 'REJECTED'))))
$$;
