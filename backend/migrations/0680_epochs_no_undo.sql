-- 0680_epochs_no_undo: a removed enrolment is simply picked again (issue 581; REQ-CUST-ACAD-008), so nothing remembers a removal. accepted_causes stays:
-- a pick anew of an accepted enrolment stays accepted for the causes it was accepted with.
DROP TRIGGER enrolments_forget_undo ON enrolments;
DROP FUNCTION enrolments_forget_undo();
DROP INDEX enrolments_undo_idx;
ALTER TABLE enrolments
    DROP COLUMN undo_id,
    DROP COLUMN undo_by,
    DROP COLUMN undo_version,
    DROP COLUMN undo_status,
    DROP COLUMN undo_causes,
    DROP COLUMN undo_slot,
    DROP COLUMN undo_rank,
    DROP COLUMN undo_instead;
DELETE FROM background_jobs WHERE kind = 'epochs.forget_removals';
