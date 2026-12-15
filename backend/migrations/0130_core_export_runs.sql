-- 0130_core_export_runs: the history of the exports (slice 2E.1; REQ-TECH-SYS-011, REQ-CUST-GOV-021; UJ-13.S3,
-- UJ-17.S42, E19). Every download of a participant list or of the enrolments of an epoch is one row: who, when, what,
-- how many rows and, when the office exported although a warning stood (people without an external ID), the
-- override and its reason. The table is core's (ExportSink, ADR-24) and knows no feature: `subject_id` is the
-- offering or the epoch the export is about and `subject_label` its title as the history shows it, both plain
-- because the record they name belongs to a feature. The previous binary neither reads nor writes it.
CREATE TABLE export_runs (
    export_id       uuid        PRIMARY KEY DEFAULT uuidv7(),
    kind            text        NOT NULL CHECK (kind IN ('PARTICIPANTS_CSV', 'PARTICIPANTS_PDF', 'ENROLMENTS_CSV')),
    -- Where the file went: a download now; an export target joins with its phase.
    target          text        NOT NULL DEFAULT 'DOWNLOAD' CHECK (target IN ('DOWNLOAD')),
    subject_id      uuid,
    subject_label   text        NOT NULL CHECK (subject_label <> ''),
    row_count       integer     NOT NULL CHECK (row_count >= 0),
    exported_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    exported_at     timestamptz NOT NULL,
    override        boolean     NOT NULL DEFAULT false,
    override_reason text        CHECK (override_reason <> '' AND char_length(override_reason) <= 500),
    CHECK (override = (override_reason IS NOT NULL))
);

CREATE INDEX export_runs_recent ON export_runs (exported_at DESC, export_id DESC);

COMMENT ON TABLE export_runs IS 'retention: OPERATIONAL (who exported what and when: the kind, the title of the offering or epoch, the row count and an override reason; no names of students)';
