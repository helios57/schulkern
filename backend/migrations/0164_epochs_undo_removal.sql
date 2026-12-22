-- 0164_epochs_undo_removal: Rückgängig of a removal or a swap in the planner restores the enrolment as it was (REQ-CUST-ACAD-008; UJ-15.S63,
-- E63, E64). A removal by the plan's own commands remembers the state it ended, who removed it and the row version it left; any later
-- change of the row makes the memory void, because the version no longer matches. undo_beside holds the enrolments and self modules the
-- plan had beside it: only a clash with a newer one keeps it from coming back. The previous binary neither reads nor writes the
-- columns: a row it cancels has none (or a void one) and is not restored, only picked again.
ALTER TABLE enrolments
    ADD COLUMN undo_status  text CHECK (undo_status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')),
    ADD COLUMN undo_version bigint,
    ADD COLUMN undo_beside  uuid[],
    ADD COLUMN undo_by      uuid REFERENCES users (user_id) ON DELETE SET NULL;
