-- 0300_comm_messages: messages between a family and the school, one conversation per child and person, never a group (feature comm, slice 8A.3;
-- REQ-CUST-COMM-003, -004, -014; UJ-04.S2, S7, S40, E4, E5; DATA-MODEL §3).
--
-- A conversation stores whom it was written to. Who reads it is asked at every read and never stored: whose link, teaching or duty ended reads
-- nothing of it any more.

-- When messages to a teacher wait: the row without a person is the school's, a teacher who chose her own has one too. No times: no quiet hours
-- at night; weekend: Saturday and Sunday are quiet all day. A version is never used twice, also after a row was removed.
CREATE SEQUENCE quiet_hours_version;
CREATE TABLE quiet_hours (
    user_id     uuid     REFERENCES users (user_id) ON DELETE CASCADE,
    starts_at   time,
    ends_at     time,
    weekend     boolean  NOT NULL,
    row_version bigint   NOT NULL DEFAULT nextval('quiet_hours_version'),
    UNIQUE NULLS NOT DISTINCT (user_id),
    CHECK ((starts_at IS NULL) = (ends_at IS NULL)),
    CHECK (starts_at <> ends_at)
);
COMMENT ON TABLE quiet_hours IS 'retention: OPERATIONAL';
INSERT INTO quiet_hours (starts_at, ends_at, weekend) VALUES ('17:30', '07:30', true);

CREATE TABLE threads (
    thread_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id     uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    -- The guardian, or the student herself.
    family_user_id uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    -- The other side: teachers (thread_participants), the office, finance, or whoever is on a duty.
    kind           text        NOT NULL CHECK (kind IN ('TEACHER', 'OFFICE', 'FINANCE', 'DUTY')),
    -- The duty as its feature names it, and its name for the families (people.Duty).
    duty           text        CHECK (duty <> ''),
    duty_name      text        CHECK (duty_name <> ''),
    -- The school admin reads along.
    with_admin     boolean     NOT NULL DEFAULT false,
    topic          text        NOT NULL CHECK (btrim(topic) <> '' AND char_length(topic) <= 80),
    created_at     timestamptz NOT NULL,
    CHECK ((kind = 'DUTY') = (duty IS NOT NULL) AND (kind = 'DUTY') = (duty_name IS NOT NULL)),
    CHECK (kind = 'TEACHER' OR NOT with_admin)
);
CREATE INDEX threads_family_idx ON threads (family_user_id);
CREATE INDEX threads_student_idx ON threads (student_id);
COMMENT ON TABLE threads IS 'retention: OPERATIONAL';

-- The teacher of a conversation (leads) and the colleague who reads along.
CREATE TABLE thread_participants (
    thread_id uuid    NOT NULL REFERENCES threads (thread_id) ON DELETE CASCADE,
    user_id   uuid    NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    leads     boolean NOT NULL,
    PRIMARY KEY (thread_id, user_id)
);
CREATE INDEX thread_participants_user_idx ON thread_participants (user_id);
COMMENT ON TABLE thread_participants IS 'retention: OPERATIONAL';

CREATE TABLE messages (
    message_id     uuid        PRIMARY KEY DEFAULT uuidv7(),
    thread_id      uuid        NOT NULL REFERENCES threads (thread_id) ON DELETE CASCADE,
    author_user_id uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    -- The family wrote it; false: the school.
    from_family    boolean     NOT NULL,
    body           text        NOT NULL CHECK (btrim(body) <> '' AND char_length(body) <= 4000),
    -- It went to whoever is on duty at once.
    urgent         boolean     NOT NULL DEFAULT false,
    sent_at        timestamptz NOT NULL
);
CREATE INDEX messages_thread_idx ON messages (thread_id, sent_at);
COMMENT ON TABLE messages IS 'retention: OPERATIONAL';

-- When a message reaches each person it is for, after her quiet hours; before that she reads nothing of it. told_at: she got the notice, or it
-- was settled that she gets none.
CREATE TABLE message_deliveries (
    message_id uuid        NOT NULL REFERENCES messages (message_id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    deliver_at timestamptz NOT NULL,
    told_at    timestamptz,
    PRIMARY KEY (message_id, user_id)
);
CREATE INDEX message_deliveries_user_idx ON message_deliveries (user_id);
COMMENT ON TABLE message_deliveries IS 'retention: OPERATIONAL';

-- How far each person has read a conversation: the moment the last message she saw reached her.
CREATE TABLE thread_reads (
    thread_id uuid        NOT NULL REFERENCES threads (thread_id) ON DELETE CASCADE,
    user_id   uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    read_to   timestamptz NOT NULL,
    -- That message, for two that came at the same moment.
    message   uuid        NOT NULL,
    PRIMARY KEY (thread_id, user_id)
);
COMMENT ON TABLE thread_reads IS 'retention: OPERATIONAL';

-- The files of the messages. message_id is NULL between the upload and the sending.
CREATE TABLE message_attachments (
    attachment_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    message_id    uuid        REFERENCES messages (message_id) ON DELETE CASCADE,
    position      smallint    NOT NULL DEFAULT 0,
    file_name     text        NOT NULL CHECK (file_name <> '' AND char_length(file_name) <= 120),
    content_type  text        NOT NULL CHECK (content_type IN ('application/pdf', 'image/jpeg', 'image/png')),
    size_bytes    bigint      NOT NULL CHECK (size_bytes > 0),
    sha256        text        NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    uploaded_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    uploaded_at   timestamptz NOT NULL
);
CREATE INDEX message_attachments_message_idx ON message_attachments (message_id);
COMMENT ON TABLE message_attachments IS 'retention: OPERATIONAL';
