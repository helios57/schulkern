-- 0492_logins_log_reads: whether uncovering and printing a login is an entry of the log beside the changes (issue #398, head of the partner school,
-- 2026-12-25; REQ-CUST-GOV-061; UJ-17.S180). A school setting of the feature logins with one row at most; no row is the default, they are
-- entries. The previous binary neither reads nor writes it and keeps writing every entry.
CREATE TABLE login_settings (
    only_row  boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    log_reads boolean NOT NULL
);
COMMENT ON TABLE login_settings IS 'retention: NONE (a setting of the school)';
