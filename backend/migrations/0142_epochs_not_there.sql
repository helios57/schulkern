-- 0142_epochs_not_there: the marks *nicht da* of the day sheet (slice 2E.6, feature epochs; REQ-CUST-ACAD-035;
-- UJ-17.S64, E32, E33). Staff mark that a student is not there on one date in one MODULE window of that day: one row per
-- student, day and window, who set it and when, and no reason or text. A mark is not an absence and is never derived from
-- half-days, leave or absence reports. The service checks that the date lies inside an epoch and that the window is a
-- MODULE window of the weekday of the date; removing a mark deletes the row. The previous binary neither reads nor writes
-- the table.

CREATE TABLE not_there_marks (
    student_id uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    day        date        NOT NULL CHECK (extract(isodow FROM day) BETWEEN 1 AND 5),
    window_id  uuid        NOT NULL REFERENCES time_windows (time_window_id) ON DELETE CASCADE,
    marked_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    marked_at  timestamptz NOT NULL,
    PRIMARY KEY (student_id, day, window_id)
);
CREATE INDEX not_there_marks_day_idx ON not_there_marks (day);
CREATE INDEX not_there_marks_window_idx ON not_there_marks (window_id);
COMMENT ON TABLE not_there_marks IS 'retention: OPERATIONAL';
