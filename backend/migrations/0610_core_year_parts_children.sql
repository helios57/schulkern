-- 0610_core_year_parts_children: the parts that name children, the coaches and the classes of the next school year (REQ-CUST-GOV-079, -080; UJ-07.S41 to
-- S44, E40).

-- The child an entry of COACHES or CLASSES is; NULL for an entry of another part. With it whoever a pickup restriction names finds the row nowhere
-- (people.Keeper), and it goes with the child. state of these parts is schulkern.core.v1.YearPartChild.
ALTER TABLE year_part_told ADD COLUMN student_id uuid REFERENCES students (student_id) ON DELETE CASCADE;
CREATE INDEX year_part_told_student_idx ON year_part_told (student_id);
ALTER TABLE year_part_feedback ADD COLUMN student_id uuid REFERENCES students (student_id) ON DELETE CASCADE;
CREATE INDEX year_part_feedback_student_idx ON year_part_feedback (student_id);

-- Who had the part when it was last saved or its changes were sent. Whoever is not among its readers any more by then is told so; it gives nobody a right.
ALTER TABLE year_parts ADD COLUMN told_to uuid[] NOT NULL DEFAULT '{}';
COMMENT ON TABLE year_parts IS 'retention: OPERATIONAL (goes with the part)';

-- Where the staff work, the one answer for whom a part is released by site and level, whatever the part, and for whose children she reads in it: the places
-- entered for her (staff_places); without one those of the children she coaches and of the classes she leads, today and in the year in preparation. Whoever
-- has neither is not in it. The dates a reader finds in the part of the dates do not follow it: they go by staff_places alone (core/dates), and without an
-- entry she reads every date. A NULL is every site or every level: a class without children has a site and no level yet. A child without a class says nothing
-- about a site, one from whom a pickup restriction keeps her nothing at all; the answer is the same whoever asks, also on a connection where a child is not
-- there (people.Keeper).
CREATE FUNCTION staff_works(p_day date) RETURNS TABLE (user_id uuid, site_id uuid, level_id uuid) LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    WITH kids AS (
        SELECT e.student_id, e.class_id, e.coach_user_id AS coach, student_level_id(e.student_id, p_day, p_day) AS level_id FROM student_enrollments e WHERE e.active_period @> p_day
        UNION ALL
        SELECT n.student_id, n.class_id, n.coach, n.level_id FROM academic_years y CROSS JOIN LATERAL year_enrolments(y.academic_year_id, p_day) n
        WHERE NOT year_released(y.academic_year_id) AND n.state IN ('STAYS', 'ENTERS')
    ), found AS (
        SELECT w.who, c.site_id, k.level_id
        FROM kids k JOIN classes c ON c.class_id = k.class_id
        CROSS JOIN LATERAL (SELECT coalesce(k.coach, c.class_teacher_user_id) UNION SELECT c.class_teacher_user_id) w (who)
        WHERE w.who IS NOT NULL AND (k.level_id IS NOT NULL OR NOT EXISTS (SELECT 1 FROM school_levels)) AND NOT pickup_restricted(k.student_id, w.who, daterange(p_day, NULL))
        UNION
        SELECT c.class_teacher_user_id, c.site_id, NULL FROM classes c JOIN academic_years y ON y.academic_year_id = c.academic_year_id
        WHERE c.class_teacher_user_id IS NOT NULL AND c.archived_at IS NULL AND (y.period @> p_day OR NOT year_released(y.academic_year_id))
          AND NOT EXISTS (SELECT 1 FROM kids k WHERE k.class_id = c.class_id)
    )
    SELECT p.user_id, p.site_id, p.level_id FROM staff_places p
    UNION
    SELECT f.who, coalesce(f.site_id, (SELECT s.site_id FROM sites s ORDER BY s.site_id LIMIT 1)), f.level_id FROM found f
    WHERE NOT EXISTS (SELECT 1 FROM staff_places p WHERE p.user_id = f.who)
$$;
