-- 0123_core_levels_grade_labels: the school's levels (*Stufen*) and the own labels of the grades
-- (slice 1D.16; REQ-CUST-GOV-028; UJ-17.S71, S74, S77, E46, E52; ADR-24). They are school settings and
-- hold no personal data. The previous binary neither reads nor writes these tables, and the migration
-- writes no grade label, so a school that changes nothing keeps the labels its screens show.

-- A level is a range of grades (HarmoS 0 playgroup, 1-11, 12 voluntary 10th year). A student's level
-- follows from her grade, never from her class. Ranges never overlap and names are unique ignoring
-- case; both constraints are deferred, since a save moves several levels at once.
CREATE TABLE school_levels (
    level_id   uuid PRIMARY KEY DEFAULT uuidv7(),
    name       text     NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 40),
    grade_from smallint NOT NULL CHECK (grade_from BETWEEN 0 AND 12),
    grade_to   smallint NOT NULL CHECK (grade_to BETWEEN 0 AND 12),
    CHECK (grade_from <= grade_to),
    CONSTRAINT school_levels_no_overlap EXCLUDE USING gist
        ((int4range(grade_from::int, grade_to::int, '[]')) WITH &&) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT school_levels_name_key EXCLUDE USING gist
        ((lower(name)) WITH =) DEFERRABLE INITIALLY DEFERRED
);
COMMENT ON TABLE school_levels IS 'retention: NONE (a school setting, no personal data)';

INSERT INTO school_levels (name, grade_from, grade_to) VALUES
    ('Spielgruppe', 0, 0),
    ('Kindergarten', 1, 2),
    ('Primarschule', 3, 8),
    ('Orientierungsschule', 9, 12);

-- The own labels of the grades; a grade without a row shows the built-in label of the reader's language.
-- Uniqueness of the effective labels is checked on the whole list by the service, so no unique index
-- here: a swap of two labels must succeed in one save.
CREATE TABLE grade_labels (
    grade smallint PRIMARY KEY CHECK (grade BETWEEN 0 AND 12),
    label text NOT NULL CHECK (btrim(label) <> '' AND char_length(label) <= 30)
);
COMMENT ON TABLE grade_labels IS 'retention: NONE (a school setting, no personal data)';
