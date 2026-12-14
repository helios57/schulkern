-- 0124_core_class_settings: the school keeps its classes itself (slice 1D.17; REQ-CUST-GOV-029,
-- REQ-TECH-SYS-011; UJ-17.S72, S73, E47, E48, E49, E53; ADR-24). A class has no external ID: the import
-- finds it by the name the files use, and a local rename is a field_overrides row (entity CLASS, field
-- name, source_value the import's name) that every sync keeps, like any other local correction. The
-- previous binary neither reads nor writes the new columns; a class it creates gets the default
-- from_import = false, and its sync still accepts a CLASS row it never writes.

-- archived_at: NULL for an active class; an archived class has no students and leaves the lists and the
-- forms (its name still counts for the uniqueness within the school year).
-- from_import: the roster sync created or found the class (a rename then needs a correction row to
-- survive it); every class that exists now came from the roster or the seed that mirrors it.
ALTER TABLE classes
    ADD COLUMN archived_at timestamptz,
    ADD COLUMN from_import boolean NOT NULL DEFAULT false;
UPDATE classes SET from_import = true;

ALTER TABLE field_overrides DROP CONSTRAINT field_overrides_entity_check;
ALTER TABLE field_overrides
    ADD CONSTRAINT field_overrides_entity_check CHECK (entity IN ('STUDENT', 'GUARDIAN', 'STAFF', 'CLASS'));
