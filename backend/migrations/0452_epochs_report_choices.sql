-- 0452_epochs_report_choices: what somebody narrowed the evaluations to last, and whether the target is printed on the reports of a student
-- (feature epochs; REQ-CUST-ACAD-019, REQ-CUST-ACAD-026; UJ-16.S91, UJ-17.S151; #470, wish #472; DATA-MODEL §4). Without a row: everybody, and
-- the target is printed. The previous binary neither reads nor writes the tables.

CREATE TABLE report_choices (
    user_id       uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    site_id       uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    level_id      uuid        REFERENCES school_levels (level_id) ON DELETE SET NULL,
    coach_user_id uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at    timestamptz NOT NULL
);
COMMENT ON TABLE report_choices IS 'retention: OPERATIONAL (a person''s own view setting; no personal data beyond the person)';

CREATE TABLE report_print_settings (
    student_id   uuid        PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    print_target boolean     NOT NULL,
    updated_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL
);
COMMENT ON TABLE report_print_settings IS 'retention: ACADEMIC with the student (the cascade)';
