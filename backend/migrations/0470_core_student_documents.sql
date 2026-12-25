-- 0470_core_student_documents: the sealed store for the documents of a child (package documents; slice 9B.17; REQ-CUST-GOV-073; UJ-06.S85, E85;
-- ADR-24, DATA-MODEL §4). It lies in core, because several features keep documents of a child and none may import another. The previous binary
-- neither reads nor writes the table.

-- A document of a child on the shelf of what keeps it. info_sealed holds the key of the file and its name, sealed with internal/crypto, AAD =
-- student_id ":" document_id; the file itself lies in the blob store, sealed under that key. by_family: a guardian sent it, so it waits until the
-- office has checked it; what the office files itself is checked at once.
CREATE TABLE student_documents (
    document_id  uuid        PRIMARY KEY,
    student_id   uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    shelf        text        NOT NULL CHECK (shelf ~ '^[A-Z_]{1,40}$'),
    info_sealed  bytea       NOT NULL CHECK (octet_length(info_sealed) > 30),
    file_sha256  text        NOT NULL CHECK (file_sha256 ~ '^[0-9a-f]{64}$'),
    content_type text        NOT NULL CHECK (content_type IN ('application/pdf', 'image/jpeg', 'image/png')),
    size_bytes   bigint      NOT NULL CHECK (size_bytes > 0),
    by_family    boolean     NOT NULL,
    uploaded_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    uploaded_at  timestamptz NOT NULL,
    checked_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    checked_at   timestamptz CHECK (checked_at >= uploaded_at),
    UNIQUE (student_id, document_id), -- what the sealed value is bound to
    CHECK (by_family OR checked_at IS NOT NULL),
    CHECK (checked_at IS NOT NULL OR checked_by IS NULL)
);
CREATE INDEX student_documents_student_idx ON student_documents (student_id, shelf, uploaded_at);
CREATE INDEX student_documents_file_idx ON student_documents (file_sha256);
COMMENT ON TABLE student_documents IS 'retention: HEALTH (as long as the feature that keeps the shelf says)';
