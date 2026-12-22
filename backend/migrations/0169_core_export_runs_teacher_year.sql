-- 0169_core_export_runs_teacher_year: the history of the exports (0130) knows one more kind, the students of a teacher in a school year as a
-- CSV (slice 2G.6; REQ-CUST-ACAD-026, REQ-TECH-SYS-011; UJ-16.S27): `subject_id` is the account of the teacher, whose name
-- the history reads when it is shown, and `subject_label` the school year or the epoch the list covers. The previous binary writes only the kinds it knows and shows this one without a name of its own.
ALTER TABLE export_runs DROP CONSTRAINT export_runs_kind_check;
ALTER TABLE export_runs ADD CONSTRAINT export_runs_kind_check
    CHECK (kind IN ('PARTICIPANTS_CSV', 'PARTICIPANTS_PDF', 'ENROLMENTS_CSV', 'TEACHER_YEAR_CSV'));
