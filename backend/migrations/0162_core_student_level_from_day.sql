-- 0162_core_student_level_from_day: a level set by hand holds from a day on (issue #361; REQ-CUST-GOV-028,
-- REQ-CUST-ACAD-038, -040; UJ-17.S76, S101, E54, E102; ADR-24). student_levels stays what the previous binary knows, one
-- row per student and school year: the level by hand that holds until the end of the year, now with its first day
-- (NULL: the whole school year, as every row so far and every row the previous binary writes). What held before a later
-- change stands in student_level_history, so an earlier epoch keeps its level. The two never overlap.

ALTER TABLE student_levels ADD COLUMN from_day date;

CREATE TABLE student_level_history (
    student_id       uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id),
    level_id         uuid        NOT NULL REFERENCES school_levels (level_id),
    period           daterange   NOT NULL CHECK (NOT isempty(period) AND lower(period) IS NOT NULL AND upper(period) IS NOT NULL),
    set_by           uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    set_at           timestamptz NOT NULL,
    PRIMARY KEY (student_id, academic_year_id, period WITHOUT OVERLAPS)
);
CREATE INDEX student_level_history_level_idx ON student_level_history (level_id);
COMMENT ON TABLE student_level_history IS 'retention: ACADEMIC';

-- The level a student holds by hand on p_day; NULL when the level of her grade counts. p_since is the first day of the
-- span the question is about: a level that begins after it waits for the next span (an epoch that has begun keeps its
-- level). For a plain day p_since is p_day. A student who joined the school year within the span counts from her first day.
CREATE FUNCTION student_hand_level_id(p_student uuid, p_day date, p_since date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce(
        (SELECT h.level_id FROM student_level_history h
         WHERE h.student_id = p_student AND h.academic_year_id = y.academic_year_id AND h.period @> y.day),
        (SELECT sl.level_id FROM student_levels sl
         WHERE sl.student_id = p_student AND sl.academic_year_id = y.academic_year_id AND (sl.from_day IS NULL OR sl.from_day <= y.day)))
    FROM (SELECT c.academic_year_id,
                 least(p_day, greatest(p_since, (SELECT min(lower(x.active_period)) FROM student_enrollments x JOIN classes xc ON xc.class_id = x.class_id
                                                 WHERE x.student_id = p_student AND xc.academic_year_id = c.academic_year_id))) AS day
          FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
          WHERE se.student_id = p_student AND se.active_period @> p_day) y
$$;

-- The level of a student on p_day: the one by hand (student_hand_level_id), else the school level that holds her grade;
-- NULL without one or without an enrolment. This is the one answer to "which level has she": every reader calls it.
CREATE FUNCTION student_level_id(p_student uuid, p_day date, p_since date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce(student_hand_level_id(p_student, p_day, p_since),
                    (SELECT l.level_id FROM school_levels l WHERE se.grade BETWEEN l.grade_from AND l.grade_to))
    FROM student_enrollments se WHERE se.student_id = p_student AND se.active_period @> p_day
$$;

-- The grid of a student on p_day (DATA-MODEL §4): of her class's site on that day and of her level as above.
CREATE FUNCTION student_grid_id(p_student uuid, p_day date, p_since date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce((
        SELECT g.time_grid_id
        FROM (SELECT coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)) AS site_id,
                     student_level_id(p_student, p_day, p_since) AS level_id
              FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
              WHERE se.student_id = p_student AND se.active_period @> p_day) s
        JOIN time_grids g ON (g.site_id IS NULL OR g.site_id = s.site_id) AND (g.level_id IS NULL OR g.level_id = s.level_id)
        ORDER BY (g.site_id IS NOT NULL AND g.level_id IS NOT NULL) DESC, (g.site_id IS NOT NULL) DESC, (g.level_id IS NOT NULL) DESC
        LIMIT 1), default_time_grid_id())
$$;

-- The same for a plain day; the previous binary calls it.
CREATE OR REPLACE FUNCTION student_grid_id(p_student uuid, p_day date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT student_grid_id(p_student, p_day, p_day)
$$;
