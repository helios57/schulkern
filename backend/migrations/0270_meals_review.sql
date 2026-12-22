-- 0270_meals_review: what the review of the lunch asked for (REQ-CUST-OPS-003, -004; UJ-03.S12, E11; DATA-MODEL §4). The previous binary reads
-- and writes none of the new columns.
-- A subscription whose site staff chose stays there; every other one follows the site of the student's class.
ALTER TABLE meal_subscriptions ADD COLUMN site_chosen boolean NOT NULL DEFAULT false;
-- The export that took a line: the file of an export can be made again, so no answer of a command keeps it.
ALTER TABLE billable_lines ADD COLUMN export_id uuid REFERENCES export_runs (export_id) CHECK (export_id IS NULL OR consumed_at IS NOT NULL);
CREATE INDEX billable_lines_export ON billable_lines (export_id) WHERE export_id IS NOT NULL;
