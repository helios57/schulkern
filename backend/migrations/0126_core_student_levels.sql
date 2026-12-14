-- 0126_core_student_levels: a student's level set by hand for a school year (slice 2D.15; REQ-CUST-GOV-028,
-- REQ-CUST-ACAD-038, -040; UJ-17.S76, E54; ADR-24, ADR-27). One row per student and school year; no row means the
-- level that holds her grade. A class or grade change in the year leaves the row alone, the next school year has no
-- row, and a reset deletes it. The previous binary neither reads nor writes the table; it keeps the grid of the level
-- of her grade, which is what student_grid_id returned before.

CREATE TABLE student_levels (
    student_id       uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id),
    level_id         uuid        NOT NULL REFERENCES school_levels (level_id),
    set_by           uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    set_at           timestamptz NOT NULL,
    PRIMARY KEY (student_id, academic_year_id)
);
CREATE INDEX student_levels_level_idx ON student_levels (level_id);
COMMENT ON TABLE student_levels IS 'retention: ACADEMIC';

-- The grid of a student on a day (DATA-MODEL §4): as in 0125, but her level is the one set by hand for the school year
-- of her class on that day, else the school level that holds her grade.
CREATE OR REPLACE FUNCTION student_grid_id(p_student uuid, p_day date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce((
        SELECT g.time_grid_id
        FROM (SELECT coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)) AS site_id,
                     coalesce((SELECT sl.level_id FROM student_levels sl
                               WHERE sl.student_id = se.student_id AND sl.academic_year_id = c.academic_year_id),
                              (SELECT l.level_id FROM school_levels l WHERE se.grade BETWEEN l.grade_from AND l.grade_to)) AS level_id
              FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
              WHERE se.student_id = p_student AND se.active_period @> p_day) s
        JOIN time_grids g ON (g.site_id IS NULL OR g.site_id = s.site_id) AND (g.level_id IS NULL OR g.level_id = s.level_id)
        ORDER BY (g.site_id IS NOT NULL AND g.level_id IS NOT NULL) DESC, (g.site_id IS NOT NULL) DESC, (g.level_id IS NOT NULL) DESC
        LIMIT 1), default_time_grid_id())
$$;
