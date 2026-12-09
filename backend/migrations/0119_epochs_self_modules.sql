-- 0119_epochs_self_modules: the self module of a student (slice 2D.1, feature epochs; REQ-CUST-ACAD-010;
-- UJ-02.S3, UJ-15.S21, S23, E10, UJ-16.E5; DATA-MODEL §4). The student, or a guardian for a child without a
-- login, proposes title, goals, commitments, weekly hours and an optional time window of the school's
-- week; the coach (or the school admin) approves it or asks for a revision with a comment
-- (PROPOSED -> REVISION_REQUESTED -> PROPOSED -> APPROVED). An approved one is part of the plan: it counts
-- its weekly hours and occupies its window. A revision resubmitted by the student returns to PROPOSED. Every
-- instant is a value from clock.Clock. The previous binary neither reads nor writes the table.
CREATE TABLE self_modules (
    self_module_id   uuid         PRIMARY KEY DEFAULT uuidv7(),
    student_id       uuid         NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    epoch_id         uuid         NOT NULL REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    title            text         NOT NULL CHECK (btrim(title) <> '' AND char_length(title) <= 120),
    goals            text         NOT NULL DEFAULT '' CHECK (char_length(goals) <= 2000),
    commitments      text         NOT NULL DEFAULT '' CHECK (char_length(commitments) <= 2000),
    workload_ws      numeric(3,1) NOT NULL CHECK (workload_ws > 0),
    weekday          smallint     CHECK (weekday BETWEEN 1 AND 5),
    window_position  smallint     CHECK (window_position >= 1),
    state            text         NOT NULL DEFAULT 'PROPOSED' CHECK (state IN ('PROPOSED', 'REVISION_REQUESTED', 'APPROVED')),
    proposed_by      uuid         REFERENCES users (user_id) ON DELETE SET NULL,
    submitted_at     timestamptz  NOT NULL,
    decided_by       uuid         REFERENCES users (user_id) ON DELETE SET NULL,
    decided_at       timestamptz,
    decision_comment text         CHECK (decision_comment <> '' AND char_length(decision_comment) <= 500),
    created_at       timestamptz  NOT NULL,
    updated_at       timestamptz  NOT NULL,
    row_version      bigint       NOT NULL DEFAULT 1,
    CHECK ((weekday IS NULL) = (window_position IS NULL)),
    CHECK (state = 'PROPOSED' OR decided_at IS NOT NULL),
    CHECK (state <> 'REVISION_REQUESTED' OR decision_comment IS NOT NULL)
);
CREATE INDEX self_modules_student ON self_modules (student_id, epoch_id);
CREATE INDEX self_modules_waiting ON self_modules (epoch_id) WHERE state = 'PROPOSED';

COMMENT ON TABLE self_modules IS 'retention: ACADEMIC (a self module of a student: the proposal, the decision and the comment)';
