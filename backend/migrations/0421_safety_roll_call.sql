-- 0421_safety_roll_call: the check-in of a half-day (REQ-CUST-SAFE-001, -002, -003, -006; slices 7A.1 to 7A.3 with #521; UJ-09.S1, S10, S11, S31, S50, S98, S99, E1,
-- E3, E5, E7, E30, E42).

-- What holds for the guardians of a child who did not arrive, and from how many late arrivals in how many weeks the overview marks a child.
CREATE TABLE roll_call_settings (
    id                boolean  PRIMARY KEY DEFAULT true CHECK (id),
    window_minutes    smallint NOT NULL DEFAULT 15 CHECK (window_minutes BETWEEN 5 AND 30),
    tells_info_only   boolean  NOT NULL DEFAULT false,
    late_count        smallint NOT NULL DEFAULT 5 CHECK (late_count BETWEEN 1 AND 50),
    late_weeks        smallint NOT NULL DEFAULT 4 CHECK (late_weeks BETWEEN 1 AND 52),
    row_version       bigint   NOT NULL DEFAULT 1
);
COMMENT ON TABLE roll_call_settings IS 'retention: NONE (a school setting, no personal data)';
INSERT INTO roll_call_settings DEFAULT VALUES;

-- How a level of a site checks in; the row without both is the school's default, which holds wherever there is no own one. ticking: everybody is open until she is
-- ticked, and whoever is not when the list is finished is missing; else everybody is there until somebody says otherwise. parents_wait: the guardians are
-- told when somebody of the team or a school admin decides it. A deadline that is empty is none.
CREATE TABLE roll_call_rules (
    rule_id        uuid    PRIMARY KEY DEFAULT uuidv7(),
    site_id        uuid    REFERENCES sites (site_id) ON DELETE CASCADE,
    level_id       uuid    REFERENCES school_levels (level_id) ON DELETE CASCADE,
    school         boolean NOT NULL DEFAULT false,
    ticking        boolean NOT NULL DEFAULT false,
    parents_wait   boolean NOT NULL DEFAULT false,
    morning_due    text    NOT NULL DEFAULT '08:30' CHECK (morning_due ~ '^(([01][0-9]|2[0-3]):[0-5][0-9])?$'),
    afternoon_due  text    NOT NULL DEFAULT '13:45' CHECK (afternoon_due ~ '^(([01][0-9]|2[0-3]):[0-5][0-9])?$'),
    UNIQUE NULLS NOT DISTINCT (school, site_id, level_id),
    CHECK (NOT school OR (site_id IS NULL AND level_id IS NULL))
);
CREATE INDEX roll_call_rules_site_idx ON roll_call_rules (site_id);
CREATE INDEX roll_call_rules_level_idx ON roll_call_rules (level_id);
COMMENT ON TABLE roll_call_rules IS 'retention: NONE (a school setting, no personal data)';
INSERT INTO roll_call_rules (school) VALUES (true);

-- look_at is when a finished list is looked at again for whoever should be there and has not been ticked, open_since when somebody was reminded of that first, told_at the last reminder.
-- The list of a level at a site for a half-day (1 morning, 3 afternoon, as the parts of the day are numbered). It is there from the first tick on.
CREATE TABLE roll_calls (
    roll_call_id uuid     PRIMARY KEY DEFAULT uuidv7(),
    day          date     NOT NULL,
    half         smallint NOT NULL CHECK (half IN (1, 3)),
    site_id      uuid     REFERENCES sites (site_id) ON DELETE CASCADE,
    level_id     uuid     REFERENCES school_levels (level_id) ON DELETE CASCADE,
    done_at      timestamptz,
    done_by      uuid     REFERENCES users (user_id) ON DELETE SET NULL,
    look_at      timestamptz,
    told_at      timestamptz,
    open_since   timestamptz,
    row_version  bigint   NOT NULL DEFAULT 1,
    UNIQUE NULLS NOT DISTINCT (day, half, site_id, level_id)
);
CREATE INDEX roll_calls_site_idx ON roll_calls (site_id);
CREATE INDEX roll_calls_level_idx ON roll_calls (level_id);
CREATE INDEX roll_calls_done_by_idx ON roll_calls (done_by);
COMMENT ON TABLE roll_calls IS 'retention: SAFETY';

-- The ticks: facts that never change (rollcall_verdict.go says what they say together). arrived is when she came, for a child who was late; decides: it says which
-- of two that contradict each other holds; replaces are the ticks that the device had seen, which only say that it is later than those.
CREATE TABLE roll_call_marks (
    mark_id     uuid        PRIMARY KEY,
    student_id  uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    day         date        NOT NULL,
    half        smallint    NOT NULL CHECK (half IN (1, 3)),
    state       text        NOT NULL CHECK (state IN ('PRESENT', 'MISSING', 'OPEN')),
    arrived     text        NOT NULL DEFAULT '' CHECK (arrived ~ '^(([01][0-9]|2[0-3]):[0-5][0-9])?$'),
    user_id     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    tapped_at   timestamptz NOT NULL,
    received_at timestamptz NOT NULL,
    decides     boolean     NOT NULL DEFAULT false,
    replaces    uuid[]      NOT NULL
);
CREATE INDEX roll_call_marks_day_idx ON roll_call_marks (day, half);
CREATE INDEX roll_call_marks_student_idx ON roll_call_marks (student_id, day);
CREATE INDEX roll_call_marks_user_idx ON roll_call_marks (user_id);
COMMENT ON TABLE roll_call_marks IS 'retention: SAFETY';

-- What a finished list says of each child: result is counted in the overview, and empty for one whom nobody expected. done_at is the end of the list, held what it
-- held of her when nobody had said anything: HERE by default, BEEN there by default and away now, OPEN, EXCUSED, or empty when nobody waited for her.
CREATE TABLE roll_call_results (
    student_id uuid     NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    day        date     NOT NULL,
    half       smallint NOT NULL CHECK (half IN (1, 3)),
    result     text     NOT NULL CHECK (result IN ('', 'PRESENT', 'LATE', 'UNREPORTED', 'REPORTED')),
    done_at    timestamptz,
    held       text     NOT NULL DEFAULT '' CHECK (held IN ('', 'HERE', 'BEEN', 'OPEN', 'EXCUSED')),
    PRIMARY KEY (student_id, day, half)
);
CREATE INDEX roll_call_results_day_idx ON roll_call_results (day);
COMMENT ON TABLE roll_call_results IS 'retention: SAFETY';

-- A case may come from the check-in now: ROLL_CALL for a child who did not arrive, GONE for one who was there and is gone. window_ends: until then the
-- guardians may answer before the office is called; escalated_at: it was. seen_here: seen_* is a tick of the check-in, not one at the
-- assembly point. last_seen: where, in the words of whoever reported her. since_at is when she was
-- missed first. found_at is the time of the tick that ended the case, and only that: there is a row of roll_call_marks for it. It is empty when no tick did, also
-- when a guardian or the office said where she is; then the case counts as closed from closed_at on.
ALTER TABLE missing_child_cases
    DROP CONSTRAINT missing_child_cases_source_check,
    DROP CONSTRAINT missing_child_cases_outcome_check,
    ADD CONSTRAINT missing_child_cases_source_check CHECK (source IN ('EVACUATION', 'ROLL_CALL', 'GONE')),
    ADD CONSTRAINT missing_child_cases_outcome_check CHECK (outcome IN ('FOUND', 'WITH_PARENT', 'LATE', 'EXCUSED', 'REPORTED', 'REPLACED', 'LEFT')),
    ADD COLUMN roll_call_id uuid REFERENCES roll_calls (roll_call_id) ON DELETE SET NULL,
    ADD COLUMN half         smallint CHECK (half IN (1, 3)),
    ADD COLUMN level_name   text NOT NULL DEFAULT '',
    ADD COLUMN last_seen    text NOT NULL DEFAULT '' CHECK (char_length(last_seen) <= 120),
    ADD COLUMN since_at     timestamptz,
    ADD COLUMN found_at     timestamptz,
    ADD COLUMN seen_here    boolean NOT NULL DEFAULT false,
    ADD COLUMN window_ends  timestamptz,
    ADD COLUMN escalated_at timestamptz,
    ADD COLUMN taken_at     timestamptz,
    ADD COLUMN taken_by     uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN outcome_note text NOT NULL DEFAULT '' CHECK (char_length(outcome_note) <= 200);
CREATE INDEX missing_child_cases_roll_call_idx ON missing_child_cases (roll_call_id);
CREATE INDEX missing_child_cases_taken_by_idx ON missing_child_cases (taken_by);
-- Two reports of the same child are one case: one of a day before ends as replaced before the next one opens.
CREATE UNIQUE INDEX missing_child_cases_one_idx ON missing_child_cases (student_id) WHERE closed_at IS NULL AND source <> 'EVACUATION';

-- What each person has heard last of a child: that she is missing, that somebody has seen her while the case stays open, or how it ended. Whoever has not heard the
-- end hears it, on whichever case of hers it comes, and nobody hears it twice; whoever has heard anything but missing hears when she is missing again. Whoever knows of a case that is open today has heard that she is missing.
CREATE TABLE missing_child_words (
    student_id uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    word       text        NOT NULL CHECK (word IN ('MISSING', 'SEEN', 'ENDED')),
    told_at    timestamptz NOT NULL,
    PRIMARY KEY (student_id, user_id)
);
CREATE INDEX missing_child_words_user_idx ON missing_child_words (user_id);
COMMENT ON TABLE missing_child_words IS 'retention: SAFETY';
INSERT INTO missing_child_words (student_id, user_id, word, told_at)
SELECT m.student_id, t.user_id, CASE WHEN bool_or(m.seen_state IS NOT NULL) THEN 'SEEN' ELSE 'MISSING' END, max(m.opened_at) FROM missing_child_told t JOIN missing_child_cases m USING (case_id) WHERE m.closed_at IS NULL GROUP BY 1, 2;

-- An answer of a guardian who is linked for information only is a hint: it never ends a case.
ALTER TABLE missing_child_answers ADD COLUMN hint boolean NOT NULL DEFAULT false;

-- Every call with its result. name is whom the caller read on the list; note is what she heard.
CREATE TABLE missing_child_calls (
    call_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    case_id uuid        NOT NULL REFERENCES missing_child_cases (case_id) ON DELETE CASCADE,
    name    text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 160),
    reached boolean     NOT NULL,
    note    text        NOT NULL CHECK (char_length(note) <= 200),
    user_id uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    called_at timestamptz NOT NULL
);
CREATE INDEX missing_child_calls_case_idx ON missing_child_calls (case_id);
CREATE INDEX missing_child_calls_user_idx ON missing_child_calls (user_id);
COMMENT ON TABLE missing_child_calls IS 'retention: SAFETY (with its case)';
