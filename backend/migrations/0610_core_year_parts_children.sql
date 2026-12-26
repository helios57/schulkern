-- 0610_core_year_parts_children: the parts that name children, the coaches and the classes of the next school year (REQ-CUST-GOV-079, -080; UJ-07.S41 to
-- S44, E40).

-- The child an entry of COACHES or CLASSES is; NULL for an entry of another part. With it whoever a pickup restriction names finds the row nowhere
-- (people.Keeper), and it goes with the child. state of these parts is schulkern.core.v1.YearPartChild.
ALTER TABLE year_part_told ADD COLUMN student_id uuid REFERENCES students (student_id) ON DELETE CASCADE;
CREATE INDEX year_part_told_student_idx ON year_part_told (student_id);
ALTER TABLE year_part_feedback ADD COLUMN student_id uuid REFERENCES students (student_id) ON DELETE CASCADE;
CREATE INDEX year_part_feedback_student_idx ON year_part_feedback (student_id);

-- Where the staff work, the one answer for whom a part is released by site and level and for whose children she reads in it: the places entered for her
-- (staff_places); without one those of the children she coaches and of the classes she leads, today and in the year in preparation. Whoever has neither
-- is not in it. A NULL is every site or every level. A child without a class says nothing about a site, one from whom a pickup restriction keeps her
-- nothing at all; the answer is the same whoever asks, also on a connection where a child is not there (people.Keeper).
CREATE FUNCTION staff_works(p_day date) RETURNS TABLE (user_id uuid, site_id uuid, level_id uuid) LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT p.user_id, p.site_id, p.level_id FROM staff_places p
    UNION
    SELECT w.who, coalesce(c.site_id, (SELECT s.site_id FROM sites s ORDER BY s.site_id LIMIT 1)), k.level_id
    FROM (SELECT e.student_id, e.class_id, e.coach_user_id AS coach, student_level_id(e.student_id, p_day, p_day) AS level_id FROM student_enrollments e WHERE e.active_period @> p_day
          UNION ALL
          SELECT n.student_id, n.class_id, n.coach, n.level_id FROM academic_years y CROSS JOIN LATERAL year_enrolments(y.academic_year_id, p_day) n
          WHERE NOT year_released(y.academic_year_id) AND n.state IN ('STAYS', 'ENTERS')) k
    JOIN classes c ON c.class_id = k.class_id
    CROSS JOIN LATERAL (SELECT coalesce(k.coach, c.class_teacher_user_id) UNION SELECT c.class_teacher_user_id) w (who)
    WHERE w.who IS NOT NULL AND (k.level_id IS NOT NULL OR NOT EXISTS (SELECT 1 FROM school_levels))
      AND NOT EXISTS (SELECT 1 FROM staff_places p WHERE p.user_id = w.who) AND NOT pickup_restricted(k.student_id, w.who, daterange(p_day, NULL))
$$;
