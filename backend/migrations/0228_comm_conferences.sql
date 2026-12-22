-- 0228_comm_conferences: the conferences with parents (feature comm, slice 8A.6; REQ-CUST-COMM-006, -007; UJ-04.S3, S10, S42, E1, E9;
-- DATA-MODEL §3).

-- *Getrennte Termine für getrennte Eltern*: the school's default for a new series of slots.
ALTER TABLE comm_settings ADD COLUMN separate_conferences boolean NOT NULL DEFAULT true;

-- A series: the slots a teacher offered in one action, on one day, to the children of an audience.
CREATE TABLE conference_series (
    series_id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    teacher_user_id   uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    audience_kind     text        NOT NULL CHECK (audience_kind IN ('CLASSES', 'COACHEES', 'GROUP')),
    audience_name     text        NOT NULL DEFAULT '' CHECK (char_length(audience_name) <= 200),
    day               date        NOT NULL,
    room_id           uuid        REFERENCES rooms (room_id) ON DELETE SET NULL,
    minutes           smallint    NOT NULL CHECK (minutes BETWEEN 5 AND 240),
    separate_parents  boolean     NOT NULL,
    created_by        uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at        timestamptz NOT NULL
);
CREATE INDEX conference_series_teacher_idx ON conference_series (teacher_user_id, day);
COMMENT ON TABLE conference_series IS 'retention: OPERATIONAL';

-- The children whose guardians may book, fixed when the slots are offered.
CREATE TABLE conference_series_students (
    series_id  uuid NOT NULL REFERENCES conference_series (series_id) ON DELETE CASCADE,
    student_id uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    PRIMARY KEY (series_id, student_id)
);
CREATE INDEX conference_series_students_student_idx ON conference_series_students (student_id);
COMMENT ON TABLE conference_series_students IS 'retention: OPERATIONAL';

-- A slot. A teacher has one conversation at a time, so her slots never overlap; a removed slot stays for the history of its bookings.
CREATE TABLE conference_slots (
    slot_id         uuid      PRIMARY KEY DEFAULT uuidv7(),
    series_id       uuid      NOT NULL REFERENCES conference_series (series_id) ON DELETE CASCADE,
    teacher_user_id uuid      NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    period          tstzrange NOT NULL CHECK (NOT isempty(period) AND lower(period) IS NOT NULL AND upper(period) IS NOT NULL),
    removed         boolean   NOT NULL DEFAULT false,
    CONSTRAINT conference_slots_no_overlap EXCLUDE USING gist (teacher_user_id WITH =, period WITH &&) WHERE (NOT removed)
);
CREATE INDEX conference_slots_series_idx ON conference_slots (series_id);
COMMENT ON TABLE conference_slots IS 'retention: OPERATIONAL';

-- A booking for one child: one per slot, whoever clicks first (UJ-04.E1).
CREATE TABLE conference_bookings (
    booking_id     uuid        PRIMARY KEY DEFAULT uuidv7(),
    slot_id        uuid        NOT NULL REFERENCES conference_slots (slot_id) ON DELETE CASCADE,
    student_id     uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    status         text        NOT NULL DEFAULT 'CONFIRMED' CHECK (status IN ('CONFIRMED', 'CANCELLED')),
    note           text        CHECK (note <> '' AND char_length(note) <= 200),
    booked_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    booked_at      timestamptz NOT NULL,
    cancelled_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    cancelled_at   timestamptz,
    -- The school cancelled it, not the family: her page says so and offers the free slots.
    by_school      boolean     NOT NULL DEFAULT false,
    cancel_message text        CHECK (cancel_message <> '' AND char_length(cancel_message) <= 500),
    CHECK ((status = 'CANCELLED') = (cancelled_at IS NOT NULL)),
    CONSTRAINT conference_bookings_one_per_slot EXCLUDE USING gist (slot_id WITH =) WHERE (status = 'CONFIRMED')
);
CREATE INDEX conference_bookings_student_idx ON conference_bookings (student_id);
COMMENT ON TABLE conference_bookings IS 'retention: OPERATIONAL';

-- The guardians who come.
CREATE TABLE conference_booking_attendees (
    booking_id uuid NOT NULL REFERENCES conference_bookings (booking_id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (booking_id, user_id)
);
CREATE INDEX conference_booking_attendees_user_idx ON conference_booking_attendees (user_id);
COMMENT ON TABLE conference_booking_attendees IS 'retention: OPERATIONAL';
