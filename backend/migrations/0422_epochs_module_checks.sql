-- 0422_epochs_module_checks: the check-in of a module on the day sheet (REQ-CUST-SAFE-016; UJ-09.S100). An offering is held at most once a day.

-- A tick: she is there, or with here = false she was missing when the check-in was finished.
CREATE TABLE module_ticks (
    offering_id uuid        NOT NULL REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    day         date        NOT NULL,
    student_id  uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    here        boolean     NOT NULL,
    marked_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    marked_at   timestamptz NOT NULL,
    PRIMARY KEY (offering_id, day, student_id)
);
CREATE INDEX module_ticks_student_idx ON module_ticks (student_id);
CREATE INDEX module_ticks_marked_by_idx ON module_ticks (marked_by);
COMMENT ON TABLE module_ticks IS 'retention: OPERATIONAL';

-- The check-in is finished.
CREATE TABLE module_checks (
    offering_id uuid        NOT NULL REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    day         date        NOT NULL,
    done_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    done_at     timestamptz NOT NULL,
    PRIMARY KEY (offering_id, day)
);
CREATE INDEX module_checks_done_by_idx ON module_checks (done_by);
COMMENT ON TABLE module_checks IS 'retention: OPERATIONAL';
