-- 0493_core_deputies_by_coach: a coach enters her deputy herself, for all or for single coachees, and says whether the families hear of it
-- (issue #519, head of the partner school, 2026-12-25; REQ-CUST-GOV-030; UJ-16.S95, S96, E85). An appointment from before holds for every coachee, and its
-- families were told. The previous binary writes such ones too; it knows acts_as_coach alone, which stays as it was.
ALTER TABLE coach_deputies
    ADD COLUMN selected      boolean NOT NULL DEFAULT false,
    ADD COLUMN tell_families boolean NOT NULL DEFAULT true;

-- The coachees of an appointment with selected; without it the table holds none.
CREATE TABLE coach_deputy_students (
    deputy_id  uuid NOT NULL REFERENCES coach_deputies (deputy_id) ON DELETE CASCADE,
    student_id uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    PRIMARY KEY (deputy_id, student_id)
);
CREATE INDEX coach_deputy_students_student_idx ON coach_deputy_students (student_id);
COMMENT ON TABLE coach_deputy_students IS 'retention: OPERATIONAL';

-- The families that were told that somebody stands in for the coach of their child, who it is and from which day to which: they hear when nobody does any more or
-- not as long, whatever became of the appointment in between. The families of the appointments from before were all told.
CREATE TABLE coach_deputy_told (
    deputy_id    uuid NOT NULL REFERENCES coach_deputies (deputy_id) ON DELETE CASCADE,
    student_id   uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    told_user_id uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    first_day    date NOT NULL,
    last_day     date NOT NULL CHECK (last_day >= first_day),
    PRIMARY KEY (deputy_id, student_id, first_day)
);
CREATE INDEX coach_deputy_told_student_idx ON coach_deputy_told (student_id);
COMMENT ON TABLE coach_deputy_told IS 'retention: OPERATIONAL';
INSERT INTO coach_deputy_told (deputy_id, student_id, told_user_id, first_day, last_day)
SELECT DISTINCT d.deputy_id, e.student_id, d.deputy_user_id, lower(d.period), upper(d.period) - 1
FROM coach_deputies d JOIN student_enrollments e ON e.active_period && d.period JOIN classes c USING (class_id)
WHERE coalesce(e.coach_user_id, c.class_teacher_user_id) = d.coach_user_id;

-- Who stands in for the coach p_coach at one student on a day, NULL for nobody: the one definition of whom an appointment covers.
CREATE FUNCTION coach_deputy_for(p_coach uuid, p_student uuid, p_day date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT d.deputy_user_id FROM coach_deputies d
    WHERE d.coach_user_id = p_coach AND d.period @> p_day
      AND (NOT d.selected OR EXISTS (SELECT 1 FROM coach_deputy_students s WHERE s.deputy_id = d.deputy_id AND s.student_id = p_student))
$$;

-- Whether a user acts as the coach p_coach of a student on a day: the coach herself, or her deputy for this student. NULL for no coach.
CREATE FUNCTION acts_as_coach_of(p_student uuid, p_coach uuid, p_user uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT p_coach = p_user OR coalesce(coach_deputy_for(p_coach, p_student, p_day) = p_user, false)
$$;
