-- 0128_epochs_offering_types: the kinds (Art) of a time grid and their colours (slice 2D.11; REQ-CUST-ACAD-039, -007,
-- -036; UJ-17.S70, E45, UJ-14.S27, UJ-15.S39; ADR-27, ADR-24). A grid keeps a list of Arten: a label of the school's own
-- choosing, one of the five module kinds (fixed once saved) and an optional colour of the palette (1-12). An Art only
-- changes how an offering is shown, never a rule. No row is seeded: a kind without an own Art shows its built-in label.
-- An offering names its Art in type_id (NULL: the first Art of its kind in its grid, else the built-in label); the pair
-- (type_id, grid_id) keeps the Art on the offering's own grid. The previous binary neither reads nor writes either.

CREATE TABLE offering_types (
    type_id  uuid     PRIMARY KEY DEFAULT uuidv7(),
    grid_id  uuid     NOT NULL REFERENCES time_grids (time_grid_id) ON DELETE CASCADE,
    -- NULL: the built-in label of the kind, in each reader's language (never stored as text)
    label    text     CHECK (btrim(label) <> '' AND char_length(label) <= 30),
    kind     text     NOT NULL CHECK (kind IN ('GUIDED', 'GUIDED_TASKS', 'TASKS', 'SELF', 'STUDY_TIME')),
    colour   smallint CHECK (colour BETWEEN 1 AND 12),
    position integer  NOT NULL,
    CONSTRAINT offering_types_label_key UNIQUE (grid_id, label) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT offering_types_grid_key UNIQUE (type_id, grid_id)
);
-- At most one Art without a label per grid and kind.
CREATE UNIQUE INDEX offering_types_builtin_key ON offering_types (grid_id, kind) WHERE label IS NULL;
COMMENT ON TABLE offering_types IS 'retention: OPERATIONAL';

ALTER TABLE module_offerings ADD COLUMN type_id uuid;
ALTER TABLE module_offerings
    ADD CONSTRAINT module_offerings_type_fkey FOREIGN KEY (type_id, grid_id) REFERENCES offering_types (type_id, grid_id);
CREATE INDEX module_offerings_type_idx ON module_offerings (type_id) WHERE type_id IS NOT NULL;
