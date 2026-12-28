-- 0644_epochs_copy_enrolments: a copy of offerings can take the children along (issue #559, feature epochs; REQ-CUST-ACAD-104, -105;
-- DATA-MODEL §4, "Children Taken Along With a Copy"). What is copied before the release is preparation: the children stand in taken_along and in
-- no table of facts; the release of the draft enrols them. A whole epoch is copied once. The previous binary reads none of it and copies as before.

-- Whether a copy may take the enrolments of a level along; no row is no.
ALTER TABLE level_enrolment_rules ADD COLUMN copy_enrolments boolean NOT NULL DEFAULT false;

-- The level of the offering decides (the level of its time grid); a grid for every level copies when some level does, and then the level of each child.
CREATE FUNCTION grid_copies_enrolments(p_grid uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM level_enrolment_rules r, time_grids g
                   WHERE g.time_grid_id = p_grid AND r.copy_enrolments AND (g.level_id IS NULL OR g.level_id = r.level_id))
$$;

-- The persons who prepare epochs beside the school admin.
CREATE TABLE epoch_preparers (
    user_id  uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    named_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    named_at timestamptz NOT NULL
);
COMMENT ON TABLE epoch_preparers IS 'retention: OPERATIONAL (who prepares the epochs)';

-- The one copy of a whole epoch into another. It goes with its undo, and an epoch can be copied into again.
CREATE TABLE epoch_copies (
    epoch_id        uuid        PRIMARY KEY REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    source_epoch_id uuid        NOT NULL REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    with_enrolments boolean     NOT NULL,
    copied_by       uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    copied_at       timestamptz NOT NULL,
    CHECK (epoch_id <> source_epoch_id)
);
COMMENT ON TABLE epoch_copies IS 'retention: ACADEMIC (who copied the offerings of an epoch, and when)';

-- The drafts the copy made; row_version is that of the fresh draft, so the undo can say how many were edited since.
CREATE TABLE epoch_copy_offerings (
    offering_id uuid   PRIMARY KEY REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    epoch_id    uuid   NOT NULL REFERENCES epoch_copies (epoch_id) ON DELETE CASCADE,
    row_version bigint NOT NULL
);
CREATE INDEX epoch_copy_offerings_epoch_idx ON epoch_copy_offerings (epoch_id);
COMMENT ON TABLE epoch_copy_offerings IS 'retention: NONE (no personal data)';

-- The children taken along with the draft of an offering.
CREATE TABLE taken_along (
    offering_id uuid        NOT NULL REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    student_id  uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    state       text        NOT NULL CHECK (state IN ('LISTED', 'REMOVED', 'DROPPED', 'ENROLLED')),
    reason      text        CHECK (reason IN ('LEFT', 'OTHER_GRID', 'HALF_DAY', 'GRADE', 'CLASH', 'LEVEL', 'SERIES', 'PLAN_CONFIRMED')),
    weekday     smallint    CHECK (weekday BETWEEN 1 AND 5),
    afternoon   boolean,
    changed_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    changed_at  timestamptz NOT NULL,
    PRIMARY KEY (offering_id, student_id),
    CHECK ((state = 'DROPPED') = (reason IS NOT NULL)),
    CHECK (weekday IS NULL AND afternoon IS NULL OR weekday IS NOT NULL AND afternoon IS NOT NULL AND reason = 'HALF_DAY')
);
CREATE INDEX taken_along_student_idx ON taken_along (student_id);
COMMENT ON TABLE taken_along IS 'retention: ACADEMIC (the children a copy of an offering takes along)';

-- An enrolment of a copy that the family neither sees nor hears of, until the coach confirms the plan or the family picks the offering itself.
ALTER TABLE enrolments ADD COLUMN quiet boolean NOT NULL DEFAULT false;

-- Whether a person reads about a student as her family: the student herself or a guardian of the day, whatever else she is.
CREATE FUNCTION student_family(p_student uuid, p_user uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM students WHERE student_id = p_student AND user_id = p_user)
        OR EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
                   WHERE sg.student_id = p_student AND g.user_id = p_user AND sg.valid_period @> p_day)
$$;

-- An epoch is not made twice: no two of a school year share a day, unless the school admin saved the overlap with a reason (EPOCHS_OVERLAP).
ALTER TABLE epochs ADD CONSTRAINT epochs_no_overlap EXCLUDE USING gist (academic_year_id WITH =, active_period WITH &&) WHERE (override_at IS NULL);
