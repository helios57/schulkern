-- 0510_core_student_entries: a released school year, and the children who enter one (slice 11A.2a; REQ-CUST-ACAD-080, REQ-CUST-GOV-062,
-- REQ-CUST-GOV-064; ADR-31; docs/architecture/SCHOOL-YEAR.md §1, §3.1; UJ-07.E29, UJ-08.S4). Every instant and day is a parameter from the
-- injected clock.

-- NULL: the school prepares the year (*in Vorbereitung*), unless no year lies before it. The previous binary writes no value, so a next
-- year it creates is in preparation: the safe side.
ALTER TABLE academic_years
    ADD COLUMN released_at timestamptz,
    ADD COLUMN released_by uuid REFERENCES users (user_id) ON DELETE SET NULL;

-- A year that another one follows, or in which somebody is enrolled, is no preparation: it began, or its children are facts already.
UPDATE academic_years y SET released_at = lower(y.period)::timestamp AT TIME ZONE 'Europe/Zurich'
WHERE EXISTS (SELECT 1 FROM academic_years n WHERE lower(n.period) > lower(y.period))
   OR EXISTS (SELECT 1 FROM classes c JOIN student_enrollments e ON e.class_id = c.class_id WHERE c.academic_year_id = y.academic_year_id);

-- Whether a school year is released. The first year of an installation has nothing to be prepared from and counts as released. NULL for an
-- ID that no year has.
CREATE FUNCTION year_released(p_year uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT y.released_at IS NOT NULL OR NOT EXISTS (SELECT 1 FROM academic_years b WHERE lower(b.period) < lower(y.period))
    FROM academic_years y WHERE y.academic_year_id = p_year
$$;

-- A child who enters the school on a day and is not enrolled yet: the year of that day is in preparation or does not exist, or no class is
-- chosen. The entry belongs to the day, not to a year. It goes in the transaction in which her enrolment is written. Only
-- schoolyear.Enter writes it.
CREATE TABLE student_entries (
    student_id    uuid        PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    first_day     date        NOT NULL,
    grade         smallint    NOT NULL CHECK (grade BETWEEN 0 AND 12),
    class_id      uuid        REFERENCES classes (class_id) ON DELETE SET NULL,
    coach_user_id uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    -- A guardian the office named with her: words, no account and no right. Only the enrolment makes somebody a guardian (people.LinkGuardian).
    guardian_first_name text,
    guardian_last_name  text,
    guardian_email      text,
    source        text        NOT NULL CHECK (source IN ('OFFICE', 'ADMISSION', 'IMPORT')),
    entered_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    entered_at    timestamptz NOT NULL,
    row_version   bigint      NOT NULL DEFAULT 1,
    CHECK (num_nulls(guardian_first_name, guardian_last_name, guardian_email) IN (0, 3))
);
CREATE INDEX student_entries_first_day_idx ON student_entries (first_day);
CREATE INDEX student_entries_class_idx ON student_entries (class_id);
CREATE INDEX student_entries_coach_idx ON student_entries (coach_user_id);
COMMENT ON TABLE student_entries IS 'retention: ACADEMIC (deleted when the enrolment is written, or with the student)';
