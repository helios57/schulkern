-- 0710_core_no_handovers: whom the school does not hand a child over to is a hint of the office (core; REQ-CUST-SAFE-012; DATA-MODEL §2): a guardian of hers, or
-- a name. It blocks nothing; people.NotHandedTo reads it for the red note, the telephone lists and the logins.
CREATE TABLE no_handovers (
    no_handover_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id     uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    guardian_id    uuid        REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    person_name    text        CHECK (person_name = btrim(person_name) AND char_length(person_name) BETWEEN 1 AND 120),
    entered_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    entered_at     timestamptz NOT NULL,
    CHECK ((guardian_id IS NULL) <> (person_name IS NULL)),
    UNIQUE NULLS NOT DISTINCT (student_id, guardian_id, person_name)
);
CREATE INDEX no_handovers_guardian_idx ON no_handovers (guardian_id);
CREATE INDEX no_handovers_entered_by_idx ON no_handovers (entered_by);
COMMENT ON TABLE no_handovers IS 'retention: SAFETY (whom the school does not hand a child over to)';

-- Where the staff work (0610) follows from every child they coach or teach.
CREATE OR REPLACE FUNCTION staff_works(p_day date) RETURNS TABLE (user_id uuid, site_id uuid, level_id uuid) LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    WITH kids AS (
        SELECT e.student_id, e.class_id, e.coach_user_id AS coach, student_level_id(e.student_id, p_day, p_day) AS level_id FROM student_enrollments e WHERE e.active_period @> p_day
        UNION ALL
        SELECT n.student_id, n.class_id, n.coach, n.level_id FROM academic_years y CROSS JOIN LATERAL year_enrolments(y.academic_year_id, p_day) n
        WHERE NOT year_released(y.academic_year_id) AND n.state IN ('STAYS', 'ENTERS')
    ), found AS (
        SELECT w.who, c.site_id, k.level_id
        FROM kids k JOIN classes c ON c.class_id = k.class_id
        CROSS JOIN LATERAL (SELECT coalesce(k.coach, c.class_teacher_user_id) UNION SELECT c.class_teacher_user_id) w (who)
        WHERE w.who IS NOT NULL AND (k.level_id IS NOT NULL OR NOT EXISTS (SELECT 1 FROM school_levels))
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

DROP TABLE pickup_restrictions;
DROP FUNCTION pickup_restricted(uuid, uuid, daterange);
-- What was kept for somebody whom a restriction named: whose number an entry was, what she had reported, whom nobody told of a waiver, who does not read an entry.
ALTER TABLE phone_entries DROP COLUMN owner_id;
ALTER TABLE absences DROP COLUMN sent_first_day, DROP COLUMN sent_last_day, DROP COLUMN sent_part;
ALTER TABLE meal_day_overrides DROP COLUMN waiver_untold;
ALTER TABLE admin_audit_log DROP COLUMN named_id;
-- What waited for the office because of a restriction, and the notices about it: nobody decides or reads these kinds any more.
DELETE FROM override_requests WHERE kind = 'absences.restricted';
DELETE FROM notifications WHERE kind = 'absences.restricted_reported';
