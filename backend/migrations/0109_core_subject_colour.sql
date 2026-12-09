-- 0109_core_subject_colour: the colour of a subject (slice 2A.11; REQ-CUST-ACAD-036; UJ-17.S63, E31).
-- The number 1-12 of the palette of the school's colour tokens (--sk-subject-1 ... -12); NULL is neutral.
-- The previous binary neither reads nor writes the column.
ALTER TABLE subjects ADD COLUMN colour smallint CHECK (colour BETWEEN 1 AND 12);
