-- 0164_epochs_undo_removal: Rückgängig of a removal or a swap in the week plan (REQ-CUST-ACAD-008; UJ-15.S25, S63, E63, E64). Every enrolment that
-- one action takes out carries the ID of that removal and what its undo compares with today: the state it ended, the row version it left
-- (any later change of the row makes the memory void), who removed it, the choices and self modules it overlapped, how many others held a
-- place and the maximum then, and the enrolment that replaced it. The previous binary neither reads nor writes the columns: a row it cancels
-- has no removal or a void one.
ALTER TABLE enrolments
    ADD COLUMN undo_id      uuid,
    ADD COLUMN undo_by      uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN undo_version bigint,
    ADD COLUMN undo_status  text CHECK (undo_status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')),
    ADD COLUMN undo_beside  uuid[],
    ADD COLUMN undo_others  integer,
    ADD COLUMN undo_max     integer,
    ADD COLUMN undo_instead uuid;
CREATE INDEX enrolments_undo_idx ON enrolments (undo_id) WHERE undo_id IS NOT NULL;
