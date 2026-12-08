-- 0022_adapters_sync: the runs of the roster sync with their report and problems, and the mark of a
-- person missing from the source (REQ-CUST-GOV-009, REQ-TECH-SYS-011; DATA-MODEL §3 Adapters,
-- Roster files; UJ-17.S11–S13, E2–E4). Every timestamp is a value from clock.Clock passed as a
-- parameter (REQ-TECH-SYS-007). The previous binary neither reads nor writes these tables and columns.

-- A run of an import kind ("roster"; a feature may register further kinds). A dry run keeps the
-- uploaded files (protobuf, schulkern.core.v1.DryRunRosterRequest) so that the commit applies
-- exactly what was checked; committing empties them and keeps the report (protobuf,
-- schulkern.core.v1.SyncRun without its problems, which are rows of sync_issues).
CREATE TABLE sync_runs (
    run_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    kind        text        NOT NULL CHECK (kind <> ''),
    status      text        NOT NULL CHECK (status IN ('DRY_RUN', 'APPLIED')),
    files       bytea,
    report      bytea       NOT NULL,
    committable boolean     NOT NULL,
    created_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL,
    applied_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    applied_at  timestamptz,
    CHECK ((status = 'APPLIED') = (applied_at IS NOT NULL)),
    CHECK (status = 'DRY_RUN' OR files IS NULL)
);
CREATE INDEX sync_runs_applied_idx ON sync_runs (kind, applied_at DESC) WHERE status = 'APPLIED';

-- The problems of a run by file, line and column, in file order. line 0 is the whole file.
CREATE TABLE sync_issues (
    run_id      uuid    NOT NULL REFERENCES sync_runs (run_id) ON DELETE CASCADE,
    position    integer NOT NULL CHECK (position >= 0),
    file        text    NOT NULL CHECK (file <> ''),
    line        integer NOT NULL CHECK (line >= 0),
    column_name text    NOT NULL,
    code        text    NOT NULL CHECK (code <> ''),
    external_id text    NOT NULL,
    PRIMARY KEY (run_id, position)
);

-- A record of the source that the last committed sync did not find in the files: it keeps all its
-- data and carries "Fehlt im Import" until it is in the files again (never deleted). NULL for every
-- record the source still has and for every record added by hand.
ALTER TABLE students ADD COLUMN missing_since timestamptz;
ALTER TABLE users ADD COLUMN missing_since timestamptz;

COMMENT ON TABLE sync_runs IS 'retention: OPERATIONAL';
COMMENT ON TABLE sync_issues IS 'retention: OPERATIONAL';
