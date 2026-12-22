-- 0320_core_contact_lists: the telephone list and the class list of the school (slices 9B.5 and 9B.6; REQ-CUST-GOV-049 to -052; UJ-17.S120 to
-- S127; DATA-MODEL §2 *Contact persons*). The contact persons of a child are her guardians and her emergency contacts as they are; here are only
-- what the two lacked: a role from the school's own list, the kind of a number, an email address. The previous binary neither reads nor writes
-- the new tables and columns; what it writes has no role, and the kind of a number follows from the number.

-- The roles of the contact persons (*Mutter*, *Grosseltern*, *Beistand*), the school's own list in its own order. import_code is what the roster
-- files call three of them, whatever the school renamed them to. Names are unique ignoring case; both keys are deferred, since a save moves
-- several roles at once.
CREATE TABLE contact_roles (
    role_id     uuid     PRIMARY KEY DEFAULT uuidv7(),
    name        text     NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 40),
    place       smallint NOT NULL CHECK (place > 0),
    import_code text     UNIQUE CHECK (import_code IN ('MOTHER', 'FATHER', 'PARTNER')),
    CONSTRAINT contact_roles_place_key UNIQUE (place) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT contact_roles_name_key EXCLUDE USING gist ((lower(name)) WITH =) DEFERRABLE INITIALLY DEFERRED
);
COMMENT ON TABLE contact_roles IS 'retention: NONE (a school setting, no personal data)';
INSERT INTO contact_roles (name, place, import_code) VALUES
    ('Mutter', 1, 'MOTHER'), ('Vater', 2, 'FATHER'), ('Partner:in', 3, 'PARTNER'), ('Grosseltern', 4, NULL), ('Beistand', 5, NULL);

-- What a guardian is to a child. It is no right and outlives a change of rights, so it does not stand in student_guardians. A role in use cannot
-- be deleted (no cascade).
CREATE TABLE guardian_roles (
    student_id  uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    guardian_id uuid NOT NULL REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    role_id     uuid NOT NULL REFERENCES contact_roles (role_id),
    PRIMARY KEY (student_id, guardian_id)
);
CREATE INDEX guardian_roles_role_idx ON guardian_roles (role_id);
CREATE INDEX guardian_roles_guardian_idx ON guardian_roles (guardian_id);
COMMENT ON TABLE guardian_roles IS 'retention: ACADEMIC (goes with the student)';

-- An emergency contact has a role of the list, or what she is in the words of the family (relationship). phone_kinds says what the numbers are,
-- in their order; empty: it follows from the number.
ALTER TABLE emergency_contacts
    ADD COLUMN role_id     uuid REFERENCES contact_roles (role_id),
    ADD COLUMN phone_kinds text[] NOT NULL DEFAULT '{}',
    ADD COLUMN email       citext CHECK (char_length(email::text) <= 254),
    ADD CONSTRAINT emergency_contacts_phone_kinds_check CHECK (
        phone_kinds <@ ARRAY['MOBILE', 'PRIVATE', 'WORK'] AND cardinality(phone_kinds) IN (0, cardinality(phones)));
CREATE INDEX emergency_contacts_role_idx ON emergency_contacts (role_id);

-- A child's own mobile number, whatever her grade.
ALTER TABLE students ADD COLUMN mobile text CHECK (mobile ~ '^\+[1-9][0-9]{6,14}$');

-- The settings of the two lists: one row. row_version is the version of the roles and of the setting.
CREATE TABLE contact_list_settings (
    one               boolean PRIMARY KEY DEFAULT true CHECK (one),
    teachers_own_site boolean NOT NULL DEFAULT false,
    row_version       bigint  NOT NULL DEFAULT 1
);
COMMENT ON TABLE contact_list_settings IS 'retention: NONE (a school setting, no personal data)';
INSERT INTO contact_list_settings DEFAULT VALUES;

-- The site and the level a person narrowed a list to, per person and list (the names of the lists: package lists, ScopeLists). A row is a choice,
-- also all and all; without one the choice follows from her class.
CREATE TABLE contact_list_scopes (
    user_id    uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    list       text        NOT NULL CHECK (list ~ '^[A-Z_]{1,40}$'),
    site_id    uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    level_id   uuid        REFERENCES school_levels (level_id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, list)
);
COMMENT ON TABLE contact_list_scopes IS 'retention: OPERATIONAL (a person''s own view setting; no personal data beyond the person)';
