-- 0385_epochs_enrolment_rules: who enrols the students of each level (issue #423, feature epochs; REQ-CUST-ACAD-008, -085; UJ-02.S101 to
-- UJ-02.S103, UJ-02.E101): the student herself (beside her coach, who always may) and her guardians. A level without a row has both, as before: a
-- student with a login enrols herself, the guardians enrol a child without one. The setting goes with its level. The previous binary
-- neither reads nor writes the table and lets everyone enrol who could before.

CREATE TABLE level_enrolment_rules (
    level_id   uuid        PRIMARY KEY REFERENCES school_levels (level_id) ON DELETE CASCADE,
    student    boolean     NOT NULL,
    guardians  boolean     NOT NULL,
    updated_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL
);
COMMENT ON TABLE level_enrolment_rules IS 'retention: NONE (no personal data)';

-- Who enrols a student: 'STUDENT' herself when her level lets her and she has a login, else 'GUARDIAN' when it lets the guardians, else
-- 'COACH' alone. Her level is that of p_day, as the epoch of that day keeps it, or of her first day when she starts later. Staff who act
-- for her always may, whatever this says.
CREATE FUNCTION student_enrolled_by(p_student uuid, p_day date) RETURNS text LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN coalesce(r.student, true) AND s.user_id IS NOT NULL THEN 'STUDENT'
                WHEN coalesce(r.guardians, true) THEN 'GUARDIAN' ELSE 'COACH' END
    FROM students s
    LEFT JOIN LATERAL (SELECT greatest(p_day, lower(se.active_period)) AS day FROM student_enrollments se
                       WHERE se.student_id = s.student_id AND se.active_period && daterange(p_day, NULL)
                       ORDER BY lower(se.active_period) LIMIT 1) d ON true
    LEFT JOIN level_enrolment_rules r ON r.level_id = student_level_id(s.student_id, d.day, epoch_begins(d.day))
    WHERE s.student_id = p_student
$$;
