-- 0416_safety_evacuation: the assembly point (*Sammelplatz*; REQ-CUST-SAFE-008, slice 7B.4; UJ-09.S84 to S86, S92, E82 to E84, E87, E88, E90, E92).

-- An alarm or a drill at a site (none in a school without sites). last_sign_at is the last start or tick: by it a start joins the alarm, a tick is still
-- taken, a job reminds. counting_since is the start, and is set anew when an emergency is started while a drill runs: a tick tapped before it is a hint.
-- unknown: nobody knows who is in the house (outside the school day, or no school). The numbers are taken once, at the end;
-- unanswered are the missing of whom nobody has said yet what was with them.
CREATE TABLE evacuation_events (
    event_id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    kind             text        NOT NULL CHECK (kind IN ('DRILL', 'EMERGENCY')),
    site_id          uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    site_name        text        NOT NULL,
    day              date        NOT NULL,
    unknown          boolean     NOT NULL,
    school           boolean     NOT NULL,
    coming_from      text        NOT NULL,
    started_at       timestamptz NOT NULL,
    counting_since   timestamptz NOT NULL,
    last_sign_at     timestamptz NOT NULL,
    ended_at         timestamptz,
    not_ended        boolean     NOT NULL DEFAULT false,
    ended_by         uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    told             text        CHECK (char_length(told) <= 200),
    expected         integer     NOT NULL,
    present          integer     NOT NULL DEFAULT 0,
    not_here         integer     NOT NULL DEFAULT 0,
    added            integer     NOT NULL DEFAULT 0,
    missing_children integer     NOT NULL DEFAULT 0,
    missing_adults   integer     NOT NULL DEFAULT 0,
    missing_visits   integer     NOT NULL DEFAULT 0,
    unanswered       integer     NOT NULL DEFAULT 0,
    row_version      bigint      NOT NULL DEFAULT 1,
    CHECK (ended_at IS NOT NULL OR NOT not_ended)
);
CREATE UNIQUE INDEX evacuation_events_open_idx ON evacuation_events (coalesce(site_id, '00000000-0000-0000-0000-000000000000')) WHERE ended_at IS NULL;
CREATE INDEX evacuation_events_site_idx ON evacuation_events (site_id);
CREATE INDEX evacuation_events_ended_by_idx ON evacuation_events (ended_by);
COMMENT ON TABLE evacuation_events IS 'retention: EVACUATION (the date, the kind, the duration and the numbers stay)';

-- Every start, with the ID that the device made: one of a device without a network finds the alarm it belongs to by it. turned: *Es ist ein Ernstfall*.
CREATE TABLE evacuation_starts (
    start_id    uuid        PRIMARY KEY,
    event_id    uuid        NOT NULL REFERENCES evacuation_events (event_id) ON DELETE CASCADE,
    user_id     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    kind        text        NOT NULL CHECK (kind IN ('DRILL', 'EMERGENCY')),
    turned      boolean     NOT NULL DEFAULT false,
    tapped_at   timestamptz NOT NULL,
    received_at timestamptz NOT NULL
);
CREATE INDEX evacuation_starts_event_idx ON evacuation_starts (event_id);
CREATE INDEX evacuation_starts_user_idx ON evacuation_starts (user_id);
COMMENT ON TABLE evacuation_starts IS 'retention: EVACUATION';

-- Who was told of an alarm: the same people hear what becomes of it, and see the red bar.
CREATE TABLE evacuation_told (
    event_id uuid NOT NULL REFERENCES evacuation_events (event_id) ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (event_id, user_id)
);
CREATE INDEX evacuation_told_user_idx ON evacuation_told (user_id);
COMMENT ON TABLE evacuation_told IS 'retention: EVACUATION';

-- The list, taken over at the start; nobody goes from it. person_id is the child, the account or the member of the staff plan, the visit, or for somebody
-- typed in the ID that the device made; the names are those of the day, because a visit is deleted with its day, and of a visitor the initial alone.
-- why is what stands beside the name (safety.v1 AttendanceNote). answer: what was said at the end or afterwards about whoever was open.
CREATE TABLE evacuation_people (
    entry_id    uuid     PRIMARY KEY DEFAULT uuidv7(),
    event_id    uuid     NOT NULL REFERENCES evacuation_events (event_id) ON DELETE CASCADE,
    person_id   uuid     NOT NULL,
    student_id  uuid     REFERENCES students (student_id) ON DELETE CASCADE,
    who         text     NOT NULL CHECK (who IN ('ADULT', 'CHILD', 'VISITOR')),
    first_name  text     NOT NULL,
    last_name   text     NOT NULL,
    class_name  text     NOT NULL,
    level_id    uuid     REFERENCES school_levels (level_id) ON DELETE SET NULL,
    standing    text     NOT NULL CHECK (standing IN ('EXPECTED', 'JUST_LEFT', 'ABOUT_TO_COME', 'AWAY', 'ADDED')),
    why         smallint NOT NULL,
    other_site  text     NOT NULL,
    from_time   text     NOT NULL,
    until_time  text     NOT NULL,
    remark      text     NOT NULL,
    answer      text     CHECK (answer IN ('HOME', 'NOT_YET', 'FOUND', 'CASE')),
    answered_by uuid     REFERENCES users (user_id) ON DELETE SET NULL,
    answered_at timestamptz,
    UNIQUE (event_id, person_id),
    CHECK ((who = 'CHILD') = (student_id IS NOT NULL))
);
CREATE INDEX evacuation_people_student_idx ON evacuation_people (student_id);
CREATE INDEX evacuation_people_level_idx ON evacuation_people (level_id);
CREATE INDEX evacuation_people_answered_idx ON evacuation_people (answered_by);
COMMENT ON TABLE evacuation_people IS 'retention: EVACUATION';

-- The ticks: facts that never change. What holds of a person follows from all of them (safety.stand). late: it arrived after the end.
CREATE TABLE evacuation_marks (
    mark_id     uuid        PRIMARY KEY,
    entry_id    uuid        NOT NULL REFERENCES evacuation_people (entry_id) ON DELETE CASCADE,
    state       text        NOT NULL CHECK (state IN ('PRESENT', 'MISSING', 'NOT_HERE', 'OPEN')),
    user_id     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    tapped_at   timestamptz NOT NULL,
    received_at timestamptz NOT NULL,
    late        boolean     NOT NULL,
    replaces    uuid[]      NOT NULL
);
CREATE INDEX evacuation_marks_entry_idx ON evacuation_marks (entry_id);
CREATE INDEX evacuation_marks_user_idx ON evacuation_marks (user_id);
COMMENT ON TABLE evacuation_marks IS 'retention: EVACUATION';
