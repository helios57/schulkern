-- 0111_epochs_warnings: personal offerings and the note of a waiting enrolment (slice 2B.4, feature
-- epochs; REQ-CUST-ACAD-008, REQ-CUST-ACAD-012; UJ-14.S13, E11, UJ-15.E14; DATA-MODEL §4). An offering
-- with personal_for_student_id exists only for that student and her circle (NOT_FOUND for everyone
-- else); an enrolment with a warning is PENDING and keeps the optional note of the student. The
-- previous binary neither reads nor writes the new columns.
ALTER TABLE module_offerings
    ADD COLUMN personal_for_student_id uuid REFERENCES students (student_id) ON DELETE CASCADE;
CREATE INDEX module_offerings_personal_idx ON module_offerings (personal_for_student_id)
    WHERE personal_for_student_id IS NOT NULL;

ALTER TABLE enrolments
    ADD COLUMN student_note text CHECK (char_length(student_note) <= 500);
