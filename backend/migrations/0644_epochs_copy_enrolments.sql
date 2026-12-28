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

-- The version of the list: a save names the one it was made from, so of two school admins the second does not undo the first unseen.
CREATE TABLE epoch_preparers_version (
    one         boolean PRIMARY KEY DEFAULT true CHECK (one),
    row_version bigint  NOT NULL
);
INSERT INTO epoch_preparers_version (row_version) VALUES (1);
COMMENT ON TABLE epoch_preparers_version IS 'retention: NONE (no personal data)';

-- Whoever has no role of the team any more (teacher 4, secretary 8, school admin 256: authz) is named no more: with a new role the right does not come
-- back by itself.
CREATE FUNCTION epoch_preparer_left() RETURNS trigger LANGUAGE plpgsql SET search_path = public, pg_temp AS $$
BEGIN
    DELETE FROM epoch_preparers WHERE user_id = NEW.user_id;
    IF FOUND THEN
        UPDATE epoch_preparers_version SET row_version = row_version + 1;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER epoch_preparers_leave AFTER UPDATE OF roles ON users FOR EACH ROW WHEN (NEW.roles & 268 = 0 AND OLD.roles & 268 <> 0)
    EXECUTE FUNCTION epoch_preparer_left();

-- The one copy of a whole epoch into another. It goes with its undo, and an epoch can be copied into again: the new copy has another ID, which an undo names.
CREATE TABLE epoch_copies (
    copy_id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    epoch_id        uuid        NOT NULL UNIQUE REFERENCES epochs (epoch_id) ON DELETE CASCADE,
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

-- Whether a person reads about a student as her family: the student herself or a guardian of the day, whatever else she is. The ID of zeros is a reader
-- without an account, such as the calendar the office made for a child: it is the family of every student.
CREATE FUNCTION student_family(p_student uuid, p_user uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT p_user IS NOT DISTINCT FROM '00000000-0000-0000-0000-000000000000'::uuid
        OR EXISTS (SELECT 1 FROM students WHERE student_id = p_student AND user_id = p_user)
        OR EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
                   WHERE sg.student_id = p_student AND g.user_id = p_user AND sg.valid_period @> p_day)
$$;

-- How many places of an offering are taken, but for those of one student: counted for everybody alike, also with the enrolments the reader does not see
-- yet, so nobody gets a place that is not there.
CREATE FUNCTION places_taken(p_offering uuid, p_but uuid) RETURNS integer LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT count(*)::integer FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
    WHERE en.offering_id = p_offering AND en.status = 'CONFIRMED' AND NOT en.trial AND pl.student_id IS DISTINCT FROM p_but
$$;

-- The last place of the waitlist of an offering, counted in the same way.
CREATE FUNCTION waitlist_end(p_offering uuid, p_but uuid) RETURNS integer LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT coalesce(max(en.draw_position), 0)::integer FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
    WHERE en.offering_id = p_offering AND en.status = 'WAITLISTED' AND pl.student_id IS DISTINCT FROM p_but
$$;

-- Whether a plan that is not confirmed holds nothing but enrolments its family does not see yet, and no self module, which is never hidden: for the family it
-- is empty, whatever the staff did with it.
CREATE FUNCTION plan_unseen(p_plan uuid) RETURNS boolean LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT coalesce(bool_and(quiet), false) AND NOT EXISTS (SELECT 1 FROM epoch_plans WHERE plan_id = p_plan AND state = 'CONFIRMED') AND NOT EXISTS (
        SELECT 1 FROM epoch_plans pl JOIN self_modules sm ON sm.student_id = pl.student_id AND sm.epoch_id = pl.epoch_id WHERE pl.plan_id = p_plan)
    FROM enrolments WHERE plan_id = p_plan AND status <> 'CANCELLED'
$$;

-- The family picks the very offering herself: the enrolment it does not see is hers from now on.
CREATE FUNCTION enrolment_picked(p_plan uuid, p_offering uuid) RETURNS void LANGUAGE sql SET search_path = public, pg_temp AS $$
    UPDATE enrolments SET quiet = false WHERE plan_id = p_plan AND offering_id = p_offering AND quiet
$$;

-- An epoch is not made twice: no two of a school year share a day, unless the school admin saved the overlap with a reason (EPOCHS_OVERLAP). Where an
-- installation has epochs that share days without a reason, they stay: the later one is marked, and the mark goes when it is saved again.
ALTER TABLE epochs ADD COLUMN overlap_kept boolean NOT NULL DEFAULT false;
UPDATE epochs e SET overlap_kept = true WHERE e.override_at IS NULL AND EXISTS (
    SELECT 1 FROM epochs x WHERE x.academic_year_id = e.academic_year_id AND x.number < e.number AND x.override_at IS NULL AND x.active_period && e.active_period);
ALTER TABLE epochs ADD CONSTRAINT epochs_no_overlap EXCLUDE USING gist (academic_year_id WITH =, active_period WITH &&) WHERE (override_at IS NULL AND NOT overlap_kept);
