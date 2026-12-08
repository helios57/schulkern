-- 0006_infra_backups: the record of every backup and restore test (REQ-TECH-OPS-004, -005;
-- OPERATIONS-AND-DEPLOYMENT §5). `schulkern backup` and `schulkern restore-test` write one row per
-- run, also a failed one when the database answers; the watchdog reads the newest successful backup
-- (alert when it is older than 26 h) and mails the result of every restore test (reported_at).
-- Every timestamp is an instant from clock.Clock passed as a parameter (REQ-TECH-SYS-007).
CREATE TABLE backup_runs (
    run_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    kind        text        NOT NULL CHECK (kind IN ('BACKUP', 'RESTORE_TEST')),
    -- The backup's directory in SCHULKERN_BACKUP_DIR ("20261208T070000" or "20261208T070000-<tag>").
    name        text        NOT NULL CHECK (name ~ '^[0-9]{8}T[0-9]{6}(-[a-z0-9-]{1,32})?$' OR name = ''),
    started_at  timestamptz NOT NULL,
    finished_at timestamptz NOT NULL,
    ok          boolean     NOT NULL,
    -- A class (backup_dir, pg_dump, database, counts, blobs …), never a message.
    error_class text        CHECK (error_class ~ '^[a-z_]{1,32}$'),
    tables      integer,
    row_count   bigint,
    blobs       integer,
    bytes       bigint,
    reported_at timestamptz,
    CHECK (ok = (error_class IS NULL))
);
CREATE INDEX backup_runs_latest_idx ON backup_runs (kind, finished_at DESC) WHERE ok;
CREATE INDEX backup_runs_unreported_idx ON backup_runs (finished_at) WHERE kind = 'RESTORE_TEST' AND reported_at IS NULL;

COMMENT ON TABLE backup_runs IS 'retention: NONE (no personal data; rows older than 90 days are deleted by the next backup)';
