-- 0632_core_team_documents: the documents of the team, in the same store and by the same kinds (package papers; slice 9B.48; REQ-CUST-GOV-089; UJ-17.S204 to S206, E205,
-- E206; DATA-MODEL §4). The tables are those of the children (0470, 0631), bound to an account. No binary before this one was rolled out with a kind of 0631.

-- For which functions and which people of the team a kind is; the sites stand in site_id. role is one bit of users.roles.
ALTER TABLE document_kind_scopes
    ADD COLUMN role    integer CHECK (role > 0),
    ADD COLUMN user_id uuid REFERENCES users (user_id) ON DELETE CASCADE,
    DROP CONSTRAINT document_kind_scopes_one,
    DROP CONSTRAINT document_kind_scopes_key,
    ADD CONSTRAINT document_kind_scopes_one CHECK (num_nonnulls(site_id, level_id, grade, class_name, student_id, role, user_id) = 1),
    ADD CONSTRAINT document_kind_scopes_key UNIQUE NULLS NOT DISTINCT (kind_id, site_id, level_id, grade, class_name, student_id, role, user_id);
CREATE INDEX document_kind_scopes_user_idx ON document_kind_scopes (user_id);

-- A document of a member of the team. by_family: she sent it herself, so it waits for the school leadership. info_sealed as in student_documents, AAD = user_id ":" document_id.
CREATE TABLE staff_documents (
    document_id  uuid        PRIMARY KEY,
    user_id      uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    shelf        text        NOT NULL CHECK (shelf ~ '^[A-Z_]{1,40}$'),
    kind_id      uuid        NOT NULL REFERENCES document_kinds (kind_id),
    dated_on     date        NOT NULL,
    valid_until  date,
    info_sealed  bytea       NOT NULL CHECK (octet_length(info_sealed) > 30),
    file_sha256  text        NOT NULL CHECK (file_sha256 ~ '^[0-9a-f]{64}$'),
    content_type text        NOT NULL CHECK (content_type IN ('application/pdf', 'image/jpeg', 'image/png')),
    size_bytes   bigint      NOT NULL CHECK (size_bytes > 0),
    by_family    boolean     NOT NULL,
    uploaded_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    uploaded_at  timestamptz NOT NULL,
    checked_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    checked_at   timestamptz CHECK (checked_at >= uploaded_at),
    removed_at   timestamptz,
    removed_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    blocked_at   timestamptz,
    UNIQUE (user_id, document_id), -- what the sealed value is bound to
    CHECK (by_family OR checked_at IS NOT NULL),
    CHECK (checked_at IS NOT NULL OR checked_by IS NULL)
);
CREATE INDEX staff_documents_user_idx ON staff_documents (user_id, shelf, uploaded_at);
CREATE INDEX staff_documents_file_idx ON staff_documents (file_sha256);
CREATE INDEX staff_documents_kind_idx ON staff_documents (kind_id);
CREATE INDEX staff_documents_removed_idx ON staff_documents (removed_at) WHERE removed_at IS NOT NULL;
COMMENT ON TABLE staff_documents IS 'retention: OPERATIONAL (as long as the kind of the document says)';

-- What the leadership noted instead of a file, as in student_document_marks; AAD = user_id ":" mark_id.
CREATE TABLE staff_document_marks (
    mark_id     uuid        PRIMARY KEY,
    user_id     uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    kind_id     uuid        NOT NULL REFERENCES document_kinds (kind_id) ON DELETE CASCADE,
    mark        text        NOT NULL CHECK (mark IN ('NOT_NEEDED', 'PAPER', 'RETURNED')),
    note_sealed bytea,
    dated_on    date        NOT NULL,
    valid_until date,
    set_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    set_at      timestamptz NOT NULL,
    UNIQUE (user_id, mark_id),
    CHECK ((mark = 'PAPER') = (note_sealed IS NULL))
);
CREATE INDEX staff_document_marks_user_idx ON staff_document_marks (user_id, kind_id);
CREATE INDEX staff_document_marks_kind_idx ON staff_document_marks (kind_id);
COMMENT ON TABLE staff_document_marks IS 'retention: OPERATIONAL (as long as the kind of the document says)';

CREATE TABLE staff_document_warnings (
    kind_id uuid NOT NULL REFERENCES document_kinds (kind_id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    ends_on date NOT NULL,
    PRIMARY KEY (kind_id, user_id, ends_on)
);
CREATE INDEX staff_document_warnings_user_idx ON staff_document_warnings (user_id);
COMMENT ON TABLE staff_document_warnings IS 'retention: OPERATIONAL';

-- The start template for the team (REQ-CUST-GOV-089): the school leadership alone, until the school opens a kind to the secretariat.
INSERT INTO document_kinds (about, name, required, frequency, every_years, archive, bin, office, kept_years) VALUES
    ('TEAM', 'Arbeitsvertrag', true, 'ONCE', NULL, true, false, 'NONE', 10),
    ('TEAM', 'Diplome', false, 'ONCE', NULL, false, true, 'NONE', 1),
    ('TEAM', 'Strafregisterauszug', true, 'ONCE', NULL, true, false, 'NONE', 1),
    ('TEAM', 'Erste-Hilfe-Diplom', true, 'YEARS', 5, false, true, 'NONE', 1);
