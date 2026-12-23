-- 0389_epochs_place_priority: which grades get the places of a limited offering first (wish #441; REQ-CUST-ACAD-090; UJ-02.S116, S117,
-- E108; ADR-27, DATA-MODEL §4). The school sets a default, an offering may have a rule of its own, and an offering keeps the grades that
-- held when its places were settled. Without a setting nobody has priority and every draw is as before. The previous binary neither reads
-- nor writes any of it: a draw it runs has no priority.

-- NULL: the school's default; empty: nobody has priority here; else the grades that have.
ALTER TABLE module_offerings ADD COLUMN priority_grades smallint[]
    CHECK (priority_grades <@ ARRAY[0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]::smallint[]);
-- The grades that held when the places were settled, by a draw or because everybody had one; NULL before. No later change of a setting, of
-- the levels or of the series changes them, nor the order of the waitlist.
ALTER TABLE module_offerings ADD COLUMN settled_priority smallint[]
    CHECK (settled_priority <@ ARRAY[0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]::smallint[]);
-- Nobody had priority in what is settled so far. What was settled without a draw and has no waitlist is not seen here; it gets the same
-- with the first change of a rule, which freezes it before.
UPDATE module_offerings o SET settled_priority = '{}'
WHERE o.max_participants > 0 AND (
    EXISTS (SELECT 1 FROM draw_runs d WHERE d.offering_id = o.offering_id)
    OR EXISTS (SELECT 1 FROM offering_series s WHERE s.series_id = o.series_id AND s.whole_year AND s.settled_at IS NOT NULL)
    OR EXISTS (SELECT 1 FROM enrolments en LEFT JOIN draw_runs d ON d.draw_run_id = en.draw_run_id
               WHERE en.offering_id = o.offering_id AND (en.status = 'WAITLISTED' OR d.series_id IS NOT NULL)));

-- The default of the school; without a row nobody has priority.
CREATE TABLE epoch_priority_settings (
    only_row boolean    PRIMARY KEY DEFAULT true CHECK (only_row),
    rule     text       NOT NULL CHECK (rule IN ('NONE', 'LAST_OF_LEVEL', 'GRADES')),
    grades   smallint[] NOT NULL DEFAULT '{}' CHECK (grades <@ ARRAY[0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]::smallint[]),
    CHECK ((rule = 'GRADES') = (grades <> '{}'))
);
COMMENT ON TABLE epoch_priority_settings IS 'retention: NONE (a school setting, no personal data)';

-- The grades the school's default gives priority to in the offerings of a time grid: the chosen ones, or the last grade of the level of
-- the grid (of every level for a grid without one).
CREATE FUNCTION school_priority_grades(p_grid uuid) RETURNS smallint[] LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT CASE s.rule WHEN 'GRADES' THEN s.grades
                            WHEN 'LAST_OF_LEVEL' THEN (SELECT array_agg(l.grade_to ORDER BY l.grade_to) FROM school_levels l
                                                       JOIN time_grids g ON g.time_grid_id = p_grid
                                                       WHERE g.level_id IS NULL OR g.level_id = l.level_id) END
                     FROM epoch_priority_settings s), '{}')
$$;

-- The offering whose rule holds for an offering: itself, or the first one of its whole-year series, which has one draw for all.
CREATE FUNCTION priority_offering(p_offering uuid) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT f.offering_id FROM module_offerings o
                     JOIN offering_series s ON s.series_id = o.series_id AND s.whole_year
                     JOIN module_offerings f ON f.series_id = s.series_id JOIN epochs e ON e.epoch_id = f.epoch_id
                     WHERE o.offering_id = p_offering ORDER BY f.status = 'RELEASED' DESC, e.number, f.offering_id LIMIT 1), p_offering)
$$;

-- The grades that have priority in an offering: those that held when its places were settled, else the offering's own ones, else the
-- school's default. This is the one answer to "who has priority here".
CREATE FUNCTION offering_priority_grades(p_offering uuid) RETURNS smallint[] LANGUAGE sql STABLE AS $$
    SELECT coalesce(o.settled_priority, f.priority_grades, school_priority_grades(f.grid_id))
    FROM module_offerings o JOIN module_offerings f ON f.offering_id = priority_offering(p_offering)
    WHERE o.offering_id = p_offering
$$;

-- Whether the student of a plan stands behind others in an offering: some grades have priority there and hers in that epoch has not.
CREATE FUNCTION stands_behind(p_offering uuid, p_plan uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT coalesce(g.grades <> '{}' AND NOT coalesce((
        SELECT se.grade = ANY(g.grades) FROM epoch_plans pl JOIN student_enrollments se ON se.student_id = pl.student_id
        JOIN module_offerings f ON f.offering_id = priority_offering(p_offering) JOIN epochs e ON e.epoch_id = f.epoch_id
        WHERE pl.plan_id = p_plan AND se.active_period && e.active_period ORDER BY lower(se.active_period) DESC LIMIT 1), false), false)
    FROM (SELECT offering_priority_grades(p_offering) AS grades) g
$$;
