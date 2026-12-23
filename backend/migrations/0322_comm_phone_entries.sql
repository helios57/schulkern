-- 0322_comm_phone_entries: the parents' own phone list, *Telefonnummern zum Abmachen* (feature comm, slice 9B.8; REQ-CUST-COMM-017, -019; UJ-04.S12,
-- S64, E11, E53, E61). It takes the place of the list of a class (0233): the entries have a label and a number of their own and are kept
-- apart from the contact data. The previous binary keeps working with phone_list_consents; nothing is taken over from there, because whoever agreed to
-- that list agreed to other readers. The new binary ends what is still open in it.

-- Whom a list is for, the children of a level at a site or those of a class, and how many entries a child can have.
ALTER TABLE comm_settings
    ADD COLUMN phone_list_per     text     NOT NULL DEFAULT 'LEVEL' CHECK (phone_list_per IN ('LEVEL', 'CLASS')),
    ADD COLUMN phone_list_entries smallint NOT NULL DEFAULT 3 CHECK (phone_list_entries BETWEEN 1 AND 5);

-- One entry of a child: the label (*Mami*, a first name), the number, who released it and with which version of the text. owner_id is the guardian of
-- the child whose number it was in the contact data when it was entered: a pickup restriction that names her hides the entry, also after the office
-- stored another number for her. number_by is the guardian who entered the number herself (NULL: the office did); owner_id and number_by stay while the
-- number does, whoever changes the label, released_by is who agreed last. An entry that is withdrawn is deleted.
CREATE TABLE phone_entries (
    entry_id     uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id   uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    label        text        NOT NULL CHECK (char_length(label) BETWEEN 1 AND 30),
    number       text        NOT NULL CHECK (number ~ '^\+[1-9][0-9]{6,14}$'),
    owner_id     uuid        REFERENCES guardians (guardian_id) ON DELETE SET NULL,
    number_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    text_version smallint    NOT NULL CHECK (text_version > 0),
    by_office    boolean     NOT NULL,
    released_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    released_at  timestamptz NOT NULL,
    row_version  bigint      NOT NULL DEFAULT 1,
    UNIQUE (student_id, number)
);
COMMENT ON TABLE phone_entries IS 'retention: OPERATIONAL (until it is withdrawn, the child leaves or the school changes its lists)';

-- Who released, changed or withdrew an entry and when, without its label and number; ENDED by the school or because the child left. It goes a year
-- after the entry has gone.
CREATE TABLE phone_entry_log (
    log_id     uuid        PRIMARY KEY DEFAULT uuidv7(),
    entry_id   uuid        NOT NULL,
    student_id uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    action     text        NOT NULL CHECK (action IN ('RELEASED', 'CHANGED', 'WITHDRAWN', 'ENDED')),
    done_at    timestamptz NOT NULL,
    done_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL
);
CREATE INDEX phone_entry_log_entry_idx ON phone_entry_log (entry_id);
CREATE INDEX phone_entry_log_student_idx ON phone_entry_log (student_id);
COMMENT ON TABLE phone_entry_log IS 'retention: OPERATIONAL (a year after the entry has gone; no number)';

-- Which guardian has read that the office entered or changed an entry: until then the start page tells her.
CREATE TABLE phone_entry_seen (
    entry_id uuid NOT NULL REFERENCES phone_entries (entry_id) ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (entry_id, user_id)
);
COMMENT ON TABLE phone_entry_seen IS 'retention: OPERATIONAL (goes with the entry)';
