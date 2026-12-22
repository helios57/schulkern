-- 0226_comm_announcements: the letters and events of the school (feature comm, slice 8A.1; REQ-CUST-COMM-001, -002;
-- UJ-04.S1, E8; DATA-MODEL §3). The feature references core tables only (ADR-24) and stays off until a school lists it.

-- The settings of the communication, one row; each slice of milestone 8A adds its columns.
CREATE TABLE comm_settings (
    only_row          boolean  PRIMARY KEY DEFAULT true CHECK (only_row),
    attachment_types  text[]   NOT NULL DEFAULT '{application/pdf,image/jpeg,image/png}'
        CHECK (cardinality(attachment_types) > 0 AND attachment_types <@ '{application/pdf,image/jpeg,image/png}'::text[]),
    attachment_max_mb smallint NOT NULL DEFAULT 10 CHECK (attachment_max_mb BETWEEN 1 AND 25),
    row_version       bigint   NOT NULL DEFAULT 1
);
COMMENT ON TABLE comm_settings IS 'retention: NONE';
INSERT INTO comm_settings DEFAULT VALUES;

CREATE TABLE announcements (
    announcement_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    kind            text        NOT NULL CHECK (kind IN ('LETTER', 'EVENT')),
    state           text        NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT', 'PUBLISHED', 'CANCELLED')),
    title           text        NOT NULL CHECK (btrim(title) <> '' AND char_length(title) <= 120),
    body            text        NOT NULL DEFAULT '' CHECK (char_length(body) <= 5000),
    author_user_id  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    audience_kind   text        NOT NULL CHECK (audience_kind IN ('SCHOOL', 'LEVELS', 'CLASSES', 'COACHEES', 'GROUP')),
    group_name      text        CHECK (btrim(group_name) <> '' AND char_length(group_name) <= 60),
    -- The event.
    event_day       date,
    starts_at       time,
    ends_at         time,
    place           text        CHECK (btrim(place) <> '' AND char_length(place) <= 120),
    registration    boolean     NOT NULL DEFAULT false,
    register_until  date,
    questions       text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(questions) <= 5),
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    published_at    timestamptz,
    cancelled_at    timestamptz,
    cancelled_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    cancel_message  text        CHECK (cancel_message <> '' AND char_length(cancel_message) <= 500),
    row_version     bigint      NOT NULL DEFAULT 1,
    CHECK ((audience_kind = 'GROUP') = (group_name IS NOT NULL)),
    CHECK ((state = 'DRAFT') = (published_at IS NULL)),
    CHECK ((state = 'CANCELLED') = (cancelled_at IS NOT NULL)),
    CHECK (kind = 'EVENT' OR (event_day IS NULL AND starts_at IS NULL AND ends_at IS NULL AND place IS NULL AND NOT registration AND state <> 'CANCELLED')),
    CHECK (kind <> 'EVENT' OR (event_day IS NOT NULL AND starts_at IS NOT NULL AND ends_at IS NOT NULL AND starts_at < ends_at)),
    CHECK (registration = (register_until IS NOT NULL) AND (registration OR cardinality(questions) = 0)),
    CHECK (register_until <= event_day)
);
CREATE INDEX announcements_author_idx ON announcements (author_user_id);
COMMENT ON TABLE announcements IS 'retention: OPERATIONAL';

-- Whom the author chose: levels, classes or children, by announcements.audience_kind; no row for the school and the coachees.
CREATE TABLE announcement_audiences (
    announcement_id uuid NOT NULL REFERENCES announcements (announcement_id) ON DELETE CASCADE,
    level_id        uuid REFERENCES school_levels (level_id) ON DELETE CASCADE,
    class_id        uuid REFERENCES classes (class_id) ON DELETE CASCADE,
    student_id      uuid REFERENCES students (student_id) ON DELETE CASCADE,
    CHECK (num_nonnulls(level_id, class_id, student_id) = 1),
    UNIQUE NULLS NOT DISTINCT (announcement_id, level_id, class_id, student_id)
);
COMMENT ON TABLE announcement_audiences IS 'retention: OPERATIONAL';

-- The children an announcement reached, fixed when it was published: a move to another class or the end of the school year
-- changes nothing about a letter that was received.
CREATE TABLE announcement_students (
    announcement_id uuid NOT NULL REFERENCES announcements (announcement_id) ON DELETE CASCADE,
    student_id      uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    PRIMARY KEY (announcement_id, student_id)
);
CREATE INDEX announcement_students_student_idx ON announcement_students (student_id);
COMMENT ON TABLE announcement_students IS 'retention: OPERATIONAL';

-- The files. announcement_id is NULL between the upload and the first save; position orders them.
CREATE TABLE announcement_attachments (
    attachment_id   uuid        PRIMARY KEY DEFAULT uuidv7(),
    announcement_id uuid        REFERENCES announcements (announcement_id) ON DELETE CASCADE,
    position        smallint    NOT NULL DEFAULT 0,
    file_name       text        NOT NULL CHECK (file_name <> '' AND char_length(file_name) <= 120),
    content_type    text        NOT NULL CHECK (content_type IN ('application/pdf', 'image/jpeg', 'image/png')),
    size_bytes      bigint      NOT NULL CHECK (size_bytes > 0),
    sha256          text        NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    uploaded_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    uploaded_at     timestamptz NOT NULL
);
CREATE INDEX announcement_attachments_announcement_idx ON announcement_attachments (announcement_id);
COMMENT ON TABLE announcement_attachments IS 'retention: OPERATIONAL';

-- The answer per child: registered or not coming, with the answers in the order of announcements.questions. An answer the
-- author accepted after the deadline carries her reason (ADR-23).
CREATE TABLE announcement_responses (
    announcement_id uuid        NOT NULL,
    student_id      uuid        NOT NULL,
    coming          boolean     NOT NULL,
    answers         boolean[]   NOT NULL DEFAULT '{}',
    answered_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    answered_at     timestamptz NOT NULL,
    override_reason text        CHECK (override_reason <> '' AND char_length(override_reason) <= 500),
    override_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    override_at     timestamptz,
    PRIMARY KEY (announcement_id, student_id),
    FOREIGN KEY (announcement_id, student_id) REFERENCES announcement_students (announcement_id, student_id) ON DELETE CASCADE,
    CHECK ((override_reason IS NULL) = (override_at IS NULL)),
    CHECK (coming OR cardinality(answers) = 0)
);
COMMENT ON TABLE announcement_responses IS 'retention: OPERATIONAL';

-- What changed after publishing: fields is Protobuf (schulkern.comm.v1.AnnouncementChange).
CREATE TABLE announcement_changes (
    change_id       uuid        PRIMARY KEY DEFAULT uuidv7(),
    announcement_id uuid        NOT NULL REFERENCES announcements (announcement_id) ON DELETE CASCADE,
    changed_at      timestamptz NOT NULL,
    changed_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    payload         bytea       NOT NULL
);
CREATE INDEX announcement_changes_announcement_idx ON announcement_changes (announcement_id);
COMMENT ON TABLE announcement_changes IS 'retention: OPERATIONAL';

-- A sending: one notice to many people, written by a background job in small steps. The recipients are fixed in the transaction of
-- the change; the job takes each row and writes its notice in one transaction, so a restart goes on where it stopped and nobody is
-- told twice. params is Protobuf (NoticeParams of internal/core/notify).
CREATE TABLE comm_sendings (
    sending_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    kind            text        NOT NULL CHECK (kind LIKE 'comm.%'),
    related_id      uuid        NOT NULL,
    actor_user_id   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    params          bytea       NOT NULL,
    created_at      timestamptz NOT NULL
);
CREATE INDEX comm_sendings_related_idx ON comm_sendings (related_id);
COMMENT ON TABLE comm_sendings IS 'retention: OPERATIONAL';

CREATE TABLE comm_sending_recipients (
    sending_id uuid NOT NULL REFERENCES comm_sendings (sending_id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    student_id uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    sent_at    timestamptz,
    PRIMARY KEY (sending_id, user_id, student_id)
);
CREATE INDEX comm_sending_recipients_open_idx ON comm_sending_recipients (sending_id) WHERE sent_at IS NULL;
COMMENT ON TABLE comm_sending_recipients IS 'retention: OPERATIONAL';
