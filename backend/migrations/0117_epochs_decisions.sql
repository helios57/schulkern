-- 0117_epochs_decisions: the decision on a pending enrolment (slice 2C.2, feature epochs; REQ-CUST-ACAD-008;
-- UJ-16.S1, S7, S8, E1, E2, E3; DATA-MODEL §4, "Pending and decision"). DecideEnrolment records who decided,
-- when and the optional comment; a rejection needs its comment. An enrolment the student enrols in again
-- (a withdrawn pending one, a converted trial) clears the three columns. The previous binary neither reads
-- nor writes the columns; no enrolment is REJECTED before this slice.
ALTER TABLE enrolments
    ADD COLUMN decided_by       uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN decided_at       timestamptz,
    ADD COLUMN decision_comment text CHECK (decision_comment <> '' AND char_length(decision_comment) <= 500),
    ADD CONSTRAINT enrolments_rejected_comment CHECK (status <> 'REJECTED' OR decision_comment IS NOT NULL);
