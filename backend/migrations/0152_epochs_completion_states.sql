-- 0152_epochs_completion_states: the six states of a completion sheet and its upgrades (slice 2F.9, feature epochs; REQ-CUST-ACAD-018;
-- UJ-16.S50, S51, E40, E41). The status gains COMPLETED_UPGRADE, ATTENDED, WORK_MISSING and REMOVAL_REQUESTED, and `upgrades` holds the
-- upgrades of the sheet as a protobuf list (StoredUpgrades: date and percent, both optional). NULL means the sheet was saved before
-- this migration: the new binary reads a second attempt (retake_on, retake_percent) as the first upgrade and a COMPLETED sheet with
-- one as COMPLETED_UPGRADE, and writes the new form at the next save. The migration rewrites no row, so the previous binary keeps
-- reading the sheets; retake_on, retake_percent and late_reason stay as they are and are neither written nor shown any more.

ALTER TABLE module_completions DROP CONSTRAINT module_completions_status_check;
ALTER TABLE module_completions ADD CONSTRAINT module_completions_status_check
    CHECK (status IN ('COMPLETED', 'COMPLETED_UPGRADE', 'NOT_COMPLETED', 'ATTENDED', 'WORK_MISSING', 'REMOVAL_REQUESTED'));
ALTER TABLE module_completions ADD COLUMN upgrades bytea;
