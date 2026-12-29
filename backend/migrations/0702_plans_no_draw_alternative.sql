-- 0702_plans_no_draw_alternative: the draw moves nobody into another offering any more (issue 586). A place it gave there stays, as an
-- enrolment like any other: it names no run of an offering it is not in.
UPDATE enrolments en SET draw_run_id = NULL FROM draw_runs d WHERE d.draw_run_id = en.draw_run_id AND d.offering_id <> en.offering_id;
UPDATE enrolments SET cancel_reason = 'REMOVED' WHERE cancel_reason = 'PROMOTED';
ALTER TABLE enrolments DROP CONSTRAINT enrolments_cancel_reason_check,
    ADD CONSTRAINT enrolments_cancel_reason_check CHECK (cancel_reason IN ('REMOVED', 'WITHDRAWN', 'OFFERING_CANCELLED')),
    DROP COLUMN alternative_offering_id;
ALTER TABLE draw_runs DROP COLUMN moved, DROP COLUMN moved_to;
COMMENT ON TABLE draw_runs IS 'retention: ACADEMIC (the result of a draw: counts and a checksum, no names)';
