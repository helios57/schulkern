-- 0232_core_unused_files: a file of the store that no record names any more waits some days before it is deleted (REQ-TECH-DB-006).

CREATE TABLE unused_files (
    file_key text        PRIMARY KEY CHECK (file_key ~ '^[0-9a-f]{64}$'),
    since    timestamptz NOT NULL
);
COMMENT ON TABLE unused_files IS 'retention: NONE';
