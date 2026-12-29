-- 0701_plans_no_move: nobody moves a student into another offering in one step any more (issue 586); she is removed and enrolled.
UPDATE enrolments SET cancel_reason = 'REMOVED' WHERE cancel_reason = 'MOVED';
ALTER TABLE enrolments DROP CONSTRAINT enrolments_cancel_reason_check,
    ADD CONSTRAINT enrolments_cancel_reason_check CHECK (cancel_reason IN ('REMOVED', 'WITHDRAWN', 'PROMOTED', 'OFFERING_CANCELLED'));
