-- 0146_epochs_completion_sheet: the completion sheet (slice 2F.2, feature epochs; REQ-CUST-ACAD-018; UJ-16.E11). The sheet of a
-- participant gets the assessment date, the percent required (pre-filled from the offering's pass mark by the screen, shown and
-- never enforced) and the second attempt (date and percent: a completion reached through it is COMPLETED, not a state of its
-- own). The ratings of the learning goals are a protobuf payload (StoredGoalRatings) that holds the goal text as it was copied when
-- the sheet was saved, so a later edit of the module changes no saved sheet. The coach records the completion of an approved self module in its own table.
-- The previous binary neither reads nor writes the new columns and tables.

ALTER TABLE module_completions
    ADD COLUMN assessed_on      date,
    ADD COLUMN required_percent smallint CHECK (required_percent BETWEEN 0 AND 100),
    ADD COLUMN retake_on        date,
    ADD COLUMN retake_percent   smallint CHECK (retake_percent BETWEEN 0 AND 100),
    ADD COLUMN goal_ratings     bytea;

CREATE TABLE self_module_completions (
    self_module_id uuid        PRIMARY KEY REFERENCES self_modules (self_module_id) ON DELETE CASCADE,
    status         text        NOT NULL CHECK (status IN ('COMPLETED', 'NOT_COMPLETED')),
    comment        text        NOT NULL DEFAULT '' CHECK (char_length(comment) <= 500),
    recorded_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    recorded_at    timestamptz NOT NULL,
    row_version    bigint      NOT NULL DEFAULT 1
);

COMMENT ON TABLE self_module_completions IS 'retention: ACADEMIC (the completion of an approved self module, recorded by the coach)';
