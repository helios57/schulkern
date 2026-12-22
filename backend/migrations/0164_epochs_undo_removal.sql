-- 0164_epochs_undo_removal: Rückgängig of a removal or a swap in the week plan (REQ-CUST-ACAD-008; UJ-15.S25, S63, E63, E64). Every enrolment that
-- one action takes out carries the ID of that removal and what its undo compares with today: the state it ended, the row version it left
-- (any later change of the row makes the memory void), who removed it, the causes that stood against it and were allowed ("CLASH <id>=<weight>",
-- "RULE_GRADE 9-11=1", "CAPACITY=1"; plans/causes.go), its day, time and room, and the enrolment that replaced it. A job clears them when the
-- 24 hours of the undo are over. accepted_causes holds, in the same form, what the person who accepted an enrolment accepted: a pick anew
-- stays accepted only for these. The previous binary neither reads nor writes the columns: a row it cancels has no removal or a void one, and
-- a row it accepts is asked about again when it is picked anew.
ALTER TABLE enrolments
    ADD COLUMN accepted_causes text[],
    ADD COLUMN undo_id      uuid,
    ADD COLUMN undo_by      uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN undo_version bigint,
    ADD COLUMN undo_status  text CHECK (undo_status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')),
    ADD COLUMN undo_causes  text[],
    ADD COLUMN undo_slot    text,
    ADD COLUMN undo_instead uuid;
CREATE INDEX enrolments_undo_idx ON enrolments (undo_id) WHERE undo_id IS NOT NULL;
