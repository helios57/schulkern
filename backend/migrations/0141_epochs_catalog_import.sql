-- 0141_epochs_catalog_import: the catalog import of the epochs feature (slice 2E.4; REQ-CUST-ACAD-022, REQ-TECH-SYS-011;
-- UJ-17.S48, E23, E24). The import is a kind ("catalog") of the core's runner (sync_runs, sync_issues): modules and offerings
-- that come from a file keep the source and the ID the file gave them, and a row whose ID is already there is skipped,
-- never updated. A problem of a run may now carry the value it is about ("Astronomie", "L-99"), which the page shows in its
-- text. The previous binary neither reads nor writes the new columns, which are NULL or empty.
ALTER TABLE modules
    ADD COLUMN external_source text,
    ADD COLUMN external_id     text,
    ADD CONSTRAINT modules_external_check CHECK ((external_source IS NULL) = (external_id IS NULL)),
    ADD CONSTRAINT modules_external_key UNIQUE (external_source, external_id);

ALTER TABLE module_offerings
    ADD COLUMN external_source text,
    ADD COLUMN external_id     text,
    ADD CONSTRAINT module_offerings_external_check CHECK ((external_source IS NULL) = (external_id IS NULL)),
    ADD CONSTRAINT module_offerings_external_key UNIQUE (external_source, external_id);

ALTER TABLE sync_issues ADD COLUMN detail text NOT NULL DEFAULT '' CHECK (char_length(detail) <= 200);
