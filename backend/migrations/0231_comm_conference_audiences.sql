-- 0231_comm_conference_audiences: the slots of a teacher follow whom she offered them to (feature comm; REQ-CUST-COMM-006, -007;
-- UJ-04.S42, S50, S51).

-- The classes, children or groups the slots are for, and the groups a feature with lessons knows (an offering of `epochs`, no foreign key).
ALTER TABLE conference_series ADD COLUMN audience_ids uuid[] NOT NULL DEFAULT '{}';
ALTER TABLE conference_series DROP CONSTRAINT conference_series_audience_kind_check;
ALTER TABLE conference_series ADD CONSTRAINT conference_series_audience_kind_check CHECK (audience_kind IN ('CLASSES', 'COACHEES', 'GROUP', 'OFFERING'));

-- The day from which the child is no longer among them; its family books no more, and its slot is free again.
ALTER TABLE conference_series_students ADD COLUMN left_on date;

-- Whether a person may come to a conference about a student on a day (PROFILES §3, row "Conference booking"): a guardian with custody or
-- academic view, never an information-only one. A link that ended or changed counts at once, in every list.
CREATE FUNCTION may_confer(person uuid, student uuid, day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id)
                   WHERE g.user_id = person AND sg.student_id = student AND sg.valid_period @> day AND (sg.custody OR sg.academic_view) AND NOT sg.info_only)
$$;
