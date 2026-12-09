-- 0115_epochs_plan_submit: the instant a plan was submitted (slice 2B.7, feature epochs;
-- REQ-CUST-ACAD-008; UJ-15.E5, UJ-13.S2; DATA-MODEL §4). submitted_at is set by SubmitPlan (DRAFT to
-- SUBMITTED) and cleared when a change of the student or a guardian returns the plan to DRAFT. The
-- previous binary neither reads nor writes the column.
ALTER TABLE epoch_plans ADD COLUMN submitted_at timestamptz;
