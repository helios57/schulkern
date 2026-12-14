-- 0127_epochs_student_grid_unlocks: the offerings of another level for one student (slice 2D.13;
-- REQ-CUST-ACAD-042; UJ-16.S33, E24, E25, E26, UJ-17.S75; ADR-24, ADR-27). One row per student, grid and school year:
-- the grid is unlocked for her in the epochs of that school year and ends with it (nothing is deleted at its end). Only
-- a grid that covers the site of her class and is not her own grid is stored (the service checks it); the visibility
-- below also checks the site on the day, so a row of the old site stops counting after a move of her class, and a row
-- of the grid that later becomes her own one adds nothing while it is her own. The previous binary neither reads nor
-- writes the table: it keeps the visibility of 0125, her own grid.

CREATE TABLE student_grid_unlocks (
    student_id       uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    grid_id          uuid        NOT NULL REFERENCES time_grids (time_grid_id) ON DELETE CASCADE,
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id),
    unlocked_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    unlocked_at      timestamptz NOT NULL,
    PRIMARY KEY (student_id, grid_id, academic_year_id)
);
CREATE INDEX student_grid_unlocks_grid_idx ON student_grid_unlocks (grid_id);
COMMENT ON TABLE student_grid_unlocks IS 'retention: OPERATIONAL';

-- The site of a student's class on a day (a class without a site belongs to the first site); NULL without an enrolment.
CREATE FUNCTION student_site_id(p_student uuid, p_day date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))
    FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
    WHERE se.student_id = p_student AND se.active_period @> p_day
$$;

-- Whether a grid is unlocked for a student in a school year on a day: a row of that year whose grid is not the default
-- grid and covers her site that day (a grid of one site only counts at that site).
CREATE FUNCTION student_grid_unlocked(p_student uuid, p_grid uuid, p_year uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM student_grid_unlocks u JOIN time_grids g ON g.time_grid_id = u.grid_id
        WHERE u.student_id = p_student AND u.grid_id = p_grid AND u.academic_year_id = p_year AND NOT g.is_default
          AND (g.site_id IS NULL OR g.site_id = student_site_id(p_student, p_day)))
$$;

-- Whether a student sees an offering (DATA-MODEL §4, REQ-CUST-ACAD-042): as in 0125, and also an offering of a grid
-- unlocked for her in the school year of its epoch.
CREATE OR REPLACE FUNCTION student_sees_offering(p_student uuid, p_offering uuid, p_today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
        WHERE o.offering_id = p_offering
          AND (o.personal_for_student_id = p_student
               OR o.grid_id = student_grid_id(p_student, least(greatest(p_today, lower(e.active_period)), upper(e.active_period) - 1))
               OR student_grid_unlocked(p_student, o.grid_id, e.academic_year_id,
                                        least(greatest(p_today, lower(e.active_period)), upper(e.active_period) - 1))
               OR EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
                          WHERE en.offering_id = o.offering_id AND pl.student_id = p_student
                            AND en.status NOT IN ('CANCELLED', 'REJECTED'))))
$$;
