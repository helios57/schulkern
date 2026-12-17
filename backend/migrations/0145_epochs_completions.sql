-- 0145_epochs_completions: the completions of the participants of an offering (slice 2F.1, feature epochs; REQ-CUST-ACAD-018,
-- REQ-CUST-GOV-021; UJ-16.E6, E7). One row per enrolment once its teacher recorded it: COMPLETED or NOT_COMPLETED, an optional
-- comment and the percents of the tests and the assignments (0-100). A participant without a row is *Offen*. A completion recorded
-- after the closing week of the epoch carries the reason the teacher gave (the *Ausnahme* badge; the same reason is in the audit
-- trail). The sheet with the assessment date, the second attempt and the goal ratings joins in slice 2F.2. The previous binary
-- neither reads nor writes the table.

CREATE TABLE module_completions (
    enrolment_id        uuid        PRIMARY KEY REFERENCES enrolments (enrolment_id) ON DELETE CASCADE,
    status              text        NOT NULL CHECK (status IN ('COMPLETED', 'NOT_COMPLETED')),
    comment             text        NOT NULL DEFAULT '' CHECK (char_length(comment) <= 500),
    tests_percent       smallint    CHECK (tests_percent BETWEEN 0 AND 100),
    tasks_percent smallint          CHECK (tasks_percent BETWEEN 0 AND 100),
    late_reason         text        CHECK (late_reason IS NULL OR (late_reason <> '' AND char_length(late_reason) <= 500)),
    recorded_by         uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    recorded_at         timestamptz NOT NULL,
    row_version         bigint      NOT NULL DEFAULT 1
);

COMMENT ON TABLE module_completions IS 'retention: ACADEMIC (the completion of a participant of an offering)';
