-- 0704_epochs_no_exports_page: the participant lists and the enrolments of an epoch leave as no file any more (issue 586). The history of the
-- exports is that of the lunch lines for the accounting; the list of a teacher's students and the finished year reports in one PDF stand in
-- the audit trail.
DELETE FROM export_runs WHERE kind <> 'MEAL_LINES_CSV';
ALTER TABLE export_runs DROP CONSTRAINT export_runs_kind_check;
ALTER TABLE export_runs ADD CONSTRAINT export_runs_kind_check CHECK (kind = 'MEAL_LINES_CSV');
COMMENT ON TABLE export_runs IS 'retention: OPERATIONAL (who exported what and when: the kind, the month, the row count and an override reason; no names of students)';
