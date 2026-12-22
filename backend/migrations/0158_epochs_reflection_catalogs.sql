-- 0158_epochs_reflection_catalogs: the questions of the weekly and the epoch reflection as a setting of the school (slice 2F.11,
-- feature epochs; REQ-CUST-ACAD-024, -057; UJ-15.S32, S47, E34, UJ-17.S94, E94; DATA-MODEL §4).
--
-- reflection_catalogs: one row per version, never updated and never deleted; the highest version holds. The payload is a Protobuf
-- (StoredReflectionCatalog): the scale, the statements and the questions, each a built-in text (its key) or a text of the school. A
-- school that has never answered or changed anything has no row and reads the built-in set, which becomes version 1 when the first
-- answer or the first change is saved.
CREATE TABLE reflection_catalogs (
    catalog_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    version    integer     NOT NULL UNIQUE CHECK (version > 0),
    payload    bytea       NOT NULL,
    created_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL
);

COMMENT ON TABLE reflection_catalogs IS 'retention: NONE (no personal data)';

-- plan_reflections.catalog_id: the version the statements and questions of the entry were answered with; NULL while it holds no
-- such answer (also for the entries of before with their three answers). The previous binary neither reads nor writes it.
ALTER TABLE plan_reflections ADD COLUMN catalog_id uuid REFERENCES reflection_catalogs (catalog_id);
