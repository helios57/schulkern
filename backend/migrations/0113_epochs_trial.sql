-- 0113_epochs_trial: trial participation (slice 2B.8, feature epochs; REQ-CUST-ACAD-021; UJ-15.S29;
-- DATA-MODEL §4, "Trial"). A trial (Schnuppern) is a flag on the enrolment, not a state: it is saved
-- as PENDING with the warning TRIAL, takes no place and no part in the draw, and counts no WS. Turning
-- it into a regular enrolment clears the flag. A trial is never REQUESTED or WAITLISTED. The previous
-- binary neither reads nor writes the new column.
ALTER TABLE enrolments
    ADD COLUMN trial boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT enrolments_trial_state CHECK (NOT trial OR status IN ('PENDING', 'CONFIRMED', 'REJECTED', 'CANCELLED'));
