-- 0116_epochs_plan_coach: the coach's decision on an epoch plan (slice 2C.1, feature epochs;
-- REQ-CUST-ACAD-008; UJ-16.S2, S3, S4, E4; DATA-MODEL §4). ConfirmPlan sets confirmed_by and confirmed_at
-- (and the override columns when the workload was below the minimum: ADR-23), ReturnPlan sets the plan to
-- DRAFT with coach_note, returned_by and returned_at. A change of the student or a
-- guardian to a plan that was not a draft clears the decision columns; the return note stays until the
-- next submit clears it. The previous binary neither reads nor writes the columns.
ALTER TABLE epoch_plans
    ADD COLUMN confirmed_by    uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN confirmed_at    timestamptz,
    ADD COLUMN coach_note      text CHECK (coach_note <> '' AND char_length(coach_note) <= 500),
    ADD COLUMN returned_by     uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN returned_at     timestamptz,
    ADD COLUMN override_reason text CHECK (override_reason <> '' AND char_length(override_reason) <= 500),
    ADD COLUMN override_by     uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN override_at     timestamptz;
