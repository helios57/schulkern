-- Slice 6A.2 (REQ-TECH-OPS-004, REQ-TECH-SEC-006): what a backup run says about the access log of the health data. The previous binary writes none of it.
-- log_head, log_hash, log_incidents: the number and the hash of the newest entry ever written and the closed incidents, NULL without a log. log_result: what the restore test found ("5 entries, chain VALID").
-- removed_at: when the retention removed the backup.
ALTER TABLE backup_runs
    ADD COLUMN log_head bigint,
    ADD COLUMN log_hash bytea,
    ADD COLUMN log_incidents integer,
    ADD COLUMN log_result text CHECK (char_length(log_result) <= 200),
    ADD COLUMN removed_at timestamptz,
    ADD CHECK (log_head IS NULL OR (log_hash IS NOT NULL AND log_incidents IS NOT NULL));
