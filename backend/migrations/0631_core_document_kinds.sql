-- 0631_core_document_kinds: which documents the school keeps of a child, as settings of the school, and where each child stands (package papers; slice 9B.47;
-- REQ-CUST-GOV-086 to -088; UJ-17.S200 to S203, E200 to E203; DATA-MODEL §4). The files lie in the sealed store of 0470. The previous binary knows none
-- of it: it reads and writes the shelves of the features alone, which these columns leave empty.

-- A kind of document. about: of whom. frequency: once, each school year, every_years years from the day it is dated, or until the day that stands on it. archive:
-- nobody deletes one; bin: what is deleted waits 30 days, so an archive has none. office: what the secretariat does. kept_years: how many years after somebody
-- has left, NULL for ever. notice_*: the letter of the school about it, whose file is no personal data; send_on is the day the office is reminded to send it,
-- sent_at when it did, due_on the deadline, remind_days how often whoever is missing hears again until then.
CREATE TABLE document_kinds (
    kind_id        uuid        PRIMARY KEY DEFAULT uuidv7(),
    about          text        NOT NULL DEFAULT 'CHILD' CHECK (about IN ('CHILD', 'TEAM')),
    name           text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    required       boolean     NOT NULL,
    frequency      text        NOT NULL DEFAULT 'ONCE' CHECK (frequency IN ('ONCE', 'YEARLY', 'YEARS', 'UNTIL')),
    every_years    smallint    CHECK (every_years BETWEEN 1 AND 20),
    warn_days      smallint    NOT NULL DEFAULT 60 CHECK (warn_days BETWEEN 1 AND 365),
    paper_ok       boolean     NOT NULL DEFAULT false,
    archive        boolean     NOT NULL DEFAULT false,
    bin            boolean     NOT NULL DEFAULT true,
    internal       boolean     NOT NULL DEFAULT false,
    coach_reads    boolean     NOT NULL DEFAULT false,
    team_reads     boolean     NOT NULL DEFAULT false,
    office         text        NOT NULL DEFAULT 'CHECKS' CHECK (office IN ('NONE', 'READS', 'CHECKS')),
    kept_years     smallint    DEFAULT 1 CHECK (kept_years BETWEEN 0 AND 50),
    only_people    boolean     NOT NULL DEFAULT false,
    stopped        boolean     NOT NULL DEFAULT false,
    notice_text    text        NOT NULL DEFAULT '' CHECK (char_length(notice_text) <= 2000),
    notice_name    text        NOT NULL DEFAULT '' CHECK (char_length(notice_name) <= 120),
    notice_type    text        NOT NULL DEFAULT '' CHECK (notice_type IN ('', 'application/pdf', 'image/jpeg', 'image/png')),
    notice_sha256  text        CHECK (notice_sha256 ~ '^[0-9a-f]{64}$'),
    send_on        date,
    due_on         date,
    remind_days    smallint    CHECK (remind_days BETWEEN 1 AND 90),
    hinted_on      date,
    sent_at        timestamptz,
    reminded_on    date,
    overdue_on     date,
    row_version    bigint      NOT NULL DEFAULT 1,
    CHECK ((frequency = 'YEARS') = (every_years IS NOT NULL)),
    CHECK (NOT (archive AND bin)),
    CHECK ((notice_sha256 IS NULL) = (notice_name = '')),
    CHECK (due_on >= send_on)
);
CREATE UNIQUE INDEX document_kinds_name_idx ON document_kinds (about, lower(name));
CREATE INDEX document_kinds_file_idx ON document_kinds (notice_sha256);
COMMENT ON TABLE document_kinds IS 'retention: NONE (a school setting, no personal data)';

-- For whom a kind is: no row is for everybody. A child needs one of the sites, if any is named, and one of the levels, grades and classes, if any is named. A class is
-- named, because its row lives for one school year. With only_people it is for the people named here and nobody else.
CREATE TABLE document_kind_scopes (
    scope_id   uuid     PRIMARY KEY DEFAULT uuidv7(),
    kind_id    uuid     NOT NULL REFERENCES document_kinds (kind_id) ON DELETE CASCADE,
    site_id    uuid     REFERENCES sites (site_id),
    level_id   uuid     REFERENCES school_levels (level_id),
    grade      smallint CHECK (grade BETWEEN 0 AND 12),
    class_name text     CHECK (char_length(class_name) BETWEEN 1 AND 60),
    student_id uuid     REFERENCES students (student_id) ON DELETE CASCADE,
    CONSTRAINT document_kind_scopes_one CHECK (num_nonnulls(site_id, level_id, grade, class_name, student_id) = 1),
    CONSTRAINT document_kind_scopes_key UNIQUE NULLS NOT DISTINCT (kind_id, site_id, level_id, grade, class_name, student_id)
);
CREATE INDEX document_kind_scopes_site_idx ON document_kind_scopes (site_id);
CREATE INDEX document_kind_scopes_level_idx ON document_kind_scopes (level_id);
CREATE INDEX document_kind_scopes_student_idx ON document_kind_scopes (student_id);
COMMENT ON TABLE document_kind_scopes IS 'retention: OPERATIONAL (a school setting; a row that names a person goes with her)';

-- What a document of the school's kinds has beside its file: the kind, the day it is dated, the last day it holds, and when it went to the bin or was blocked because it
-- was filed wrongly.
ALTER TABLE student_documents
    ADD COLUMN kind_id     uuid REFERENCES document_kinds (kind_id),
    ADD COLUMN dated_on    date,
    ADD COLUMN valid_until date,
    ADD COLUMN removed_at  timestamptz,
    ADD COLUMN removed_by  uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN blocked_at  timestamptz,
    ADD CONSTRAINT student_documents_kind_check CHECK ((kind_id IS NULL) = (dated_on IS NULL));
CREATE INDEX student_documents_kind_idx ON student_documents (kind_id);
CREATE INDEX student_documents_removed_idx ON student_documents (removed_at) WHERE removed_at IS NOT NULL;

-- What the office noted instead of a file: not needed (with a reason), received on paper (on a day), or sent back with a remark until the next one comes. note_sealed is
-- sealed with internal/crypto, AAD = student_id ":" mark_id, because a reason may say something about the child's health.
CREATE TABLE student_document_marks (
    mark_id     uuid        PRIMARY KEY,
    student_id  uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    kind_id     uuid        NOT NULL REFERENCES document_kinds (kind_id) ON DELETE CASCADE,
    mark        text        NOT NULL CHECK (mark IN ('NOT_NEEDED', 'PAPER', 'RETURNED')),
    note_sealed bytea,
    dated_on    date        NOT NULL,
    valid_until date,
    set_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    set_at      timestamptz NOT NULL,
    UNIQUE (student_id, mark_id),
    CHECK ((mark = 'PAPER') = (note_sealed IS NULL))
);
CREATE INDEX student_document_marks_student_idx ON student_document_marks (student_id, kind_id);
CREATE INDEX student_document_marks_kind_idx ON student_document_marks (kind_id);
COMMENT ON TABLE student_document_marks IS 'retention: HEALTH (as long as the kind of the document says)';

-- Whom the program told that something runs out on a day, so it tells her once.
CREATE TABLE document_warnings (
    kind_id    uuid NOT NULL REFERENCES document_kinds (kind_id) ON DELETE CASCADE,
    student_id uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    ends_on    date NOT NULL,
    PRIMARY KEY (kind_id, student_id, ends_on)
);
CREATE INDEX document_warnings_student_idx ON document_warnings (student_id);
COMMENT ON TABLE document_warnings IS 'retention: OPERATIONAL';

-- The start template (REQ-CUST-GOV-086): data that the school changes or removes, nothing in the program knows these names.
INSERT INTO document_kinds (name, required, frequency, archive, bin, kept_years) VALUES
    ('Vertrag', true, 'ONCE', true, false, 10),
    ('Zahnarztbestätigung', true, 'YEARLY', false, true, 1);
