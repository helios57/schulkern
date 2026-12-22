-- 0271_core_line_payer: a line that has left keeps who paid it, so a later credit goes to the same person although the rights of the guardians
-- have changed since (REQ-CUST-OPS-004, REQ-TECH-SYS-011; DATA-MODEL §4). The previous binary reads and writes none of the new columns.
ALTER TABLE billable_lines
    ADD COLUMN payer_user_ids uuid[],
    ADD COLUMN payer_emails   text,
    ADD CONSTRAINT billable_lines_payer_check CHECK ((payer_user_ids IS NULL) = (payer_emails IS NULL));
COMMENT ON COLUMN billable_lines.payer_user_ids IS 'who pays: written when the line is taken, or before that for a credit of a line that was taken; NULL while it is open: who has the right billing on the day pays';
-- The history of the exports may go (the reset of the demo); the lines stay taken.
ALTER TABLE billable_lines DROP CONSTRAINT billable_lines_export_id_fkey;
ALTER TABLE billable_lines ADD CONSTRAINT billable_lines_export_id_fkey FOREIGN KEY (export_id) REFERENCES export_runs (export_id) ON DELETE SET NULL;
