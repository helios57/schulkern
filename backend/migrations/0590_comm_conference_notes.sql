-- 0590_comm_conference_notes: the notes of the conferences and the short talks (feature comm, slice 9B.45; REQ-CUST-COMM-028, -029; UJ-04.S95 to S97, E94, E95;
-- DATA-MODEL §3).

-- A short talk about a child that nobody planned: a call, a word at the gate, an email. guardian_id: with whom; empty for nobody the school has as her guardian.
-- What was said is its first note. apart: when it was shared the parents came to a conference each, so only the household of the guardian reads it.
CREATE TABLE conference_talks (
    talk_id     uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id  uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    kind        text        NOT NULL CHECK (kind IN ('PHONE', 'IN_PERSON', 'EMAIL', 'OTHER')),
    held_at     timestamptz NOT NULL,
    guardian_id uuid        REFERENCES guardians (guardian_id) ON DELETE SET NULL,
    apart       boolean     NOT NULL DEFAULT false,
    created_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL
);
CREATE INDEX conference_talks_student_idx ON conference_talks (student_id, held_at);
COMMENT ON TABLE conference_talks IS 'retention: OPERATIONAL (while the child is at the school, core attending.At)';

-- A version is never used twice, also not by a note that comes after one that was removed: whoever still has that one open does not write over the new one.
CREATE SEQUENCE conference_note_versions;

-- A note of a booked conference or of a short talk. INTERNAL: for the school alone; PARENTS: for the parents once shared_at is set, from then on it stays as it
-- is, and what comes later is a row of its own. The text is sealed with AAD student_id ":" place.
CREATE TABLE conference_notes (
    note_id     uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id  uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    booking_id  uuid        REFERENCES conference_bookings (booking_id) ON DELETE CASCADE,
    talk_id     uuid        REFERENCES conference_talks (talk_id) ON DELETE CASCADE,
    kind        text        NOT NULL CHECK (kind IN ('INTERNAL', 'PARENTS')),
    place       text        GENERATED ALWAYS AS ('conference_note/' || note_id::text) STORED,
    text_sealed bytea       NOT NULL CHECK (octet_length(text_sealed) > 14),
    written_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    written_at  timestamptz NOT NULL,
    shared_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    shared_at   timestamptz,
    row_version bigint      NOT NULL DEFAULT nextval('conference_note_versions'),
    CHECK (num_nonnulls(booking_id, talk_id) = 1),
    CHECK (kind = 'PARENTS' OR booking_id IS NOT NULL AND shared_at IS NULL),
    UNIQUE (student_id, place) -- what `schulkern rotate-keys` names a value by
);
-- One internal note of a conference, and one for the parents that is not shared yet, whoever is faster.
CREATE UNIQUE INDEX conference_notes_open_booking_key ON conference_notes (booking_id, kind) WHERE shared_at IS NULL;
CREATE UNIQUE INDEX conference_notes_open_talk_key ON conference_notes (talk_id) WHERE shared_at IS NULL;
CREATE INDEX conference_notes_booking_idx ON conference_notes (booking_id);
CREATE INDEX conference_notes_talk_idx ON conference_notes (talk_id);
COMMENT ON TABLE conference_notes IS 'retention: OPERATIONAL (while the child is at the school, core attending.At)';
