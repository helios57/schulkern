-- 0650_epochs_special_days: special days and weeks inside an epoch (issue #562, feature epochs; REQ-CUST-ACAD-110 to -114; DATA-MODEL §4, "Special Days").
-- A special day has a timetable and enrolments of its own, in tables of its own: nothing of it counts in the weekly hours, an evaluation, a completion or a
-- plan. What takes place on a day is answered by the functions below alone. The previous binary reads none of it.

CREATE TABLE special_days (
    special_day_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    epoch_id       uuid        NOT NULL REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    name           text        NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 80),
    first_day      date        NOT NULL,
    last_day       date        NOT NULL,
    window_opens   timestamptz NOT NULL,
    window_closes  timestamptz NOT NULL,
    in_year_report boolean     NOT NULL,
    draw_seed      bigint      NOT NULL,
    drawn_at       timestamptz,
    -- NULL is a draft, which no family finds.
    released_at    timestamptz,
    row_version    bigint      NOT NULL DEFAULT 1,
    CHECK (last_day >= first_day),
    CHECK (window_closes > window_opens)
);
CREATE INDEX special_days_epoch_idx ON special_days (epoch_id, first_day);
CREATE INDEX special_days_released_idx ON special_days (first_day, last_day) WHERE released_at IS NOT NULL;
COMMENT ON TABLE special_days IS 'retention: ACADEMIC (the special days of an epoch)';

-- For whom it holds: a site, a level, a level at a site, or without both every child; classes; single children.
CREATE TABLE special_day_places (
    special_day_id uuid NOT NULL REFERENCES special_days (special_day_id) ON DELETE CASCADE,
    site_id        uuid REFERENCES sites (site_id) ON DELETE CASCADE,
    level_id       uuid REFERENCES school_levels (level_id) ON DELETE CASCADE,
    UNIQUE NULLS NOT DISTINCT (special_day_id, site_id, level_id)
);
COMMENT ON TABLE special_day_places IS 'retention: NONE (no personal data)';
CREATE TABLE special_day_classes (
    special_day_id uuid NOT NULL REFERENCES special_days (special_day_id) ON DELETE CASCADE,
    class_id       uuid NOT NULL REFERENCES classes (class_id) ON DELETE CASCADE,
    PRIMARY KEY (special_day_id, class_id)
);
COMMENT ON TABLE special_day_classes IS 'retention: NONE (no personal data)';
CREATE TABLE special_day_students (
    special_day_id uuid NOT NULL REFERENCES special_days (special_day_id) ON DELETE CASCADE,
    student_id     uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    PRIMARY KEY (special_day_id, student_id)
);
CREATE INDEX special_day_students_student_idx ON special_day_students (student_id);
COMMENT ON TABLE special_day_students IS 'retention: ACADEMIC (the single children a special day holds for)';

-- Its times: of every day (weekday 0) or of one weekday, entered by hand or taken over from a time grid.
CREATE TABLE special_day_times (
    special_day_id uuid     NOT NULL REFERENCES special_days (special_day_id) ON DELETE CASCADE,
    weekday        smallint NOT NULL CHECK (weekday BETWEEN 0 AND 5),
    starts_at      time     NOT NULL,
    ends_at        time     NOT NULL CHECK (ends_at > starts_at),
    PRIMARY KEY (special_day_id, weekday, starts_at)
);
COMMENT ON TABLE special_day_times IS 'retention: NONE (no personal data)';

CREATE TABLE special_offerings (
    offering_id      uuid     PRIMARY KEY DEFAULT uuidv7(),
    special_day_id   uuid     NOT NULL REFERENCES special_days (special_day_id) ON DELETE CASCADE,
    title            text     NOT NULL CHECK (btrim(title) <> '' AND char_length(title) <= 100),
    description      text     NOT NULL DEFAULT '' CHECK (char_length(description) <= 1000),
    starts_at        time     NOT NULL,
    ends_at          time     NOT NULL CHECK (ends_at > starts_at),
    room_id          uuid     REFERENCES rooms (room_id),
    max_participants smallint CHECK (max_participants BETWEEN 1 AND 500),
    released         boolean  NOT NULL DEFAULT false,
    row_version      bigint   NOT NULL DEFAULT 1
);
CREATE INDEX special_offerings_day_idx ON special_offerings (special_day_id);
CREATE INDEX special_offerings_room_idx ON special_offerings (room_id);
COMMENT ON TABLE special_offerings IS 'retention: ACADEMIC (the offerings of a special day)';
CREATE TABLE special_offering_days (
    offering_id uuid NOT NULL REFERENCES special_offerings (offering_id) ON DELETE CASCADE,
    day         date NOT NULL,
    PRIMARY KEY (offering_id, day)
);
COMMENT ON TABLE special_offering_days IS 'retention: NONE (no personal data)';
CREATE TABLE special_offering_teachers (
    offering_id uuid NOT NULL REFERENCES special_offerings (offering_id) ON DELETE CASCADE,
    user_id     uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (offering_id, user_id)
);
CREATE INDEX special_offering_teachers_user_idx ON special_offering_teachers (user_id);
COMMENT ON TABLE special_offering_teachers IS 'retention: ACADEMIC (who holds an offering of a special day)';

-- PENDING waits for the teacher or the coach (after the window, or at the time of another offering of hers), REQUESTED for the draw.
CREATE TABLE special_enrolments (
    offering_id   uuid        NOT NULL REFERENCES special_offerings (offering_id) ON DELETE CASCADE,
    student_id    uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    status        text        NOT NULL CHECK (status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')),
    draw_position integer,
    entered_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    entered_at    timestamptz NOT NULL,
    PRIMARY KEY (offering_id, student_id),
    CHECK ((status = 'WAITLISTED') = (draw_position IS NOT NULL))
);
CREATE INDEX special_enrolments_student_idx ON special_enrolments (student_id);
COMMENT ON TABLE special_enrolments IS 'retention: ACADEMIC (the enrolments in the offerings of a special day)';

-- What the school admin decided about an offering of the epoch on a day of a special day: it does not take place (DROPPED), somebody else holds it
-- (SUBSTITUTE), or it takes place although the special day covers it and no child is in it (KEPT).
CREATE TABLE offering_covers (
    offering_id    uuid        NOT NULL REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    day            date        NOT NULL,
    special_day_id uuid        NOT NULL REFERENCES special_days (special_day_id) ON DELETE CASCADE,
    decision       text        NOT NULL CHECK (decision IN ('DROPPED', 'SUBSTITUTE', 'KEPT')),
    substitute_id  uuid        REFERENCES users (user_id) ON DELETE CASCADE,
    -- The time the offering had when it was last told: a notice that takes the decision back names it.
    starts_at      time,
    ends_at        time,
    decided_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    decided_at     timestamptz NOT NULL,
    PRIMARY KEY (offering_id, day),
    CHECK ((decision = 'SUBSTITUTE') = (substitute_id IS NOT NULL))
);
CREATE INDEX offering_covers_day_idx ON offering_covers (day);
CREATE INDEX offering_covers_special_idx ON offering_covers (special_day_id);
COMMENT ON TABLE offering_covers IS 'retention: ACADEMIC (what an offering does on a day its teacher is at a special day)';

-- Who stands in for the teacher of an offering on a day, as long as the offering has a lesson on it: every reader asks this view, and the package covers is
-- the one writer.
CREATE VIEW offering_substitutes AS
    SELECT c.offering_id, c.day, c.substitute_id AS user_id
    FROM offering_covers c JOIN module_offerings o ON o.offering_id = c.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
    WHERE c.decision = 'SUBSTITUTE' AND o.status = 'RELEASED' AND o.weekday = extract(isodow FROM c.day) AND e.active_period @> c.day;

-- The functions name no schema and set no search path: what is hidden from a reader (a pickup restriction, a quiet enrolment) is hidden in them too.

-- How closely a special day, released or not, holds for a child on a day: 0 she is named, 1 her class, 2 her level at her site, 3 one of the two, 4 the
-- whole school (the level her epoch began with, as in her plan); NULL when it does not hold for her, or she is not enrolled.
CREATE FUNCTION special_day_rank(p_special uuid, p_student uuid, p_day date) RETURNS integer LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN EXISTS (SELECT 1 FROM special_day_students x WHERE x.special_day_id = p_special AND x.student_id = p_student) THEN 0
                WHEN EXISTS (SELECT 1 FROM special_day_classes x WHERE x.special_day_id = p_special AND x.class_id = se.class_id) THEN 1
                ELSE (SELECT min(2 + num_nulls(x.site_id, x.level_id)) FROM special_day_places x WHERE x.special_day_id = p_special
                      AND (x.site_id IS NULL OR x.site_id = student_site_id(p_student, p_day))
                      AND (x.level_id IS NULL OR x.level_id = student_level_id(p_student, p_day, epoch_begins(p_day)))) END
    FROM student_enrollments se WHERE se.student_id = p_student AND se.active_period @> p_day LIMIT 1
$$;

-- The released special day that holds for a child on a day; of two the one that names her more closely. NULL: her usual plan.
CREATE FUNCTION special_day_of(p_student uuid, p_day date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT d.special_day_id FROM special_days d
    CROSS JOIN LATERAL (SELECT special_day_rank(d.special_day_id, p_student, p_day) AS rank) r
    WHERE d.released_at IS NOT NULL AND p_day BETWEEN d.first_day AND d.last_day AND r.rank IS NOT NULL
    ORDER BY r.rank, d.released_at, d.special_day_id LIMIT 1
$$;

-- The title, the time, the room, the site and the colour of the subject of such lessons; a time that is not known is NULL.
CREATE FUNCTION lesson_details(p_lessons uuid[])
RETURNS TABLE (lesson_id uuid, title text, starts_at time, ends_at time, room text, site_id uuid, colour smallint) LANGUAGE sql STABLE AS $$
    SELECT o.offering_id, m.title || coalesce(' · ' || nullif(o.group_label, ''), ''), coalesce(o.starts_at, fw.starts_at), coalesce(o.ends_at, lw.ends_at),
           coalesce(r.name, ''), offering_site_id(o.grid_id, o.room_id), s.colour
    FROM module_offerings o JOIN modules m ON m.module_id = o.module_id LEFT JOIN subjects s ON s.subject_id = m.subject_id LEFT JOIN rooms r ON r.room_id = o.room_id
    LEFT JOIN time_windows fw ON fw.grid_id = o.grid_id AND fw.weekday = o.weekday AND fw.position = o.first_window
    LEFT JOIN time_windows lw ON lw.grid_id = o.grid_id AND lw.weekday = o.weekday AND lw.position = o.last_window
    WHERE o.offering_id = ANY(p_lessons)
    UNION ALL
    SELECT s.self_module_id, s.title, w.starts_at, w.ends_at, '', NULL, NULL
    FROM self_modules s LEFT JOIN time_windows w ON w.grid_id = s.grid_id AND w.weekday = s.weekday AND w.position = s.window_position
    WHERE s.self_module_id = ANY(p_lessons)
    UNION ALL
    SELECT o.offering_id, o.title, o.starts_at, o.ends_at, coalesce(r.name, ''),
           CASE WHEN o.room_id IS NOT NULL THEN offering_site_id(NULL, o.room_id) END, NULL
    FROM special_offerings o LEFT JOIN rooms r ON r.room_id = o.room_id
    WHERE o.offering_id = ANY(p_lessons)
$$;

-- Whether a special day covers the level and the site of an offering of the epoch: the grid says the level, the room or the grid the site. Classes and
-- single children cover neither.
CREATE FUNCTION special_day_covers(p_special uuid, p_offering uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM module_offerings o LEFT JOIN time_grids g ON g.time_grid_id = o.grid_id JOIN special_day_places x ON x.special_day_id = p_special
                   WHERE o.offering_id = p_offering AND (x.site_id IS NULL OR x.site_id = offering_site_id(o.grid_id, o.room_id)) AND (x.level_id IS NULL OR x.level_id = g.level_id))
$$;

-- What an offering of the epoch does on one of its days: HELD; DROPPED, by a decision, or because no child is in it, a special day covers its level and
-- site and nobody keeps it; AWAY, all of its children are at a special day.
CREATE FUNCTION offering_on(p_offering uuid, p_day date) RETURNS text LANGUAGE sql STABLE AS $$
    SELECT CASE
        WHEN EXISTS (SELECT 1 FROM offering_covers c WHERE c.offering_id = p_offering AND c.day = p_day AND c.decision = 'DROPPED') THEN 'DROPPED'
        WHEN NOT EXISTS (SELECT 1 FROM special_days d WHERE d.released_at IS NOT NULL AND p_day BETWEEN d.first_day AND d.last_day) THEN 'HELD'
        WHEN NOT EXISTS (SELECT 1 FROM enrolments en WHERE en.offering_id = p_offering AND en.status = 'CONFIRMED') THEN
            CASE WHEN EXISTS (SELECT 1 FROM offering_covers c WHERE c.offering_id = p_offering AND c.day = p_day)
                   OR NOT EXISTS (SELECT 1 FROM special_days d JOIN module_offerings o ON o.offering_id = p_offering AND o.epoch_id = d.epoch_id
                                  WHERE d.released_at IS NOT NULL AND p_day BETWEEN d.first_day AND d.last_day AND special_day_covers(d.special_day_id, p_offering))
                 THEN 'HELD' ELSE 'DROPPED' END
        WHEN EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
                     WHERE en.offering_id = p_offering AND en.status = 'CONFIRMED' AND special_day_of(pl.student_id, p_day) IS NULL) THEN 'HELD'
        ELSE 'AWAY' END
$$;
CREATE FUNCTION offering_held(p_offering uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$ SELECT offering_on(p_offering, p_day) = 'HELD' $$;

-- The special day because of which an offering of the epoch is not as usual on a day: the one of the decision, of its children, or that covers it.
CREATE FUNCTION special_day_behind(p_offering uuid, p_day date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT c.special_day_id FROM offering_covers c WHERE c.offering_id = p_offering AND c.day = p_day),
        (SELECT x.special FROM (SELECT special_day_of(pl.student_id, p_day) AS special FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
                                WHERE en.offering_id = p_offering AND en.status = 'CONFIRMED') x WHERE x.special IS NOT NULL ORDER BY 1 LIMIT 1),
        (SELECT d.special_day_id FROM special_days d WHERE d.released_at IS NOT NULL AND p_day BETWEEN d.first_day AND d.last_day
           AND special_day_covers(d.special_day_id, p_offering) ORDER BY 1 LIMIT 1))
$$;

-- What children have on the days from p_first to p_last (NULL for all children), also what does not take place: the one definition behind their week and
-- student_lessons. kind: OFFERING (a confirmed place in a released offering with a weekday, a trial too), SELF (an approved self module with a time) or
-- SPECIAL. state: HELD, or DROPPED by a decision. On a special day that holds for her a child has nothing of her usual plan.
CREATE FUNCTION student_days(p_students uuid[], p_first date, p_last date)
RETURNS TABLE (day date, student_id uuid, lesson_id uuid, kind text, trial boolean, state text) LANGUAGE sql STABLE AS $$
    WITH days AS (SELECT g::date AS day, extract(isodow FROM g)::integer AS weekday FROM generate_series(p_first, p_last, interval '1 day') g),
    usual AS (
        SELECT d.day, pl.student_id, o.offering_id AS lesson_id, 'OFFERING' AS kind, en.trial, CASE WHEN c.offering_id IS NULL THEN 'HELD' ELSE 'DROPPED' END AS state
        FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN epochs e ON e.epoch_id = pl.epoch_id
        JOIN module_offerings o ON o.offering_id = en.offering_id AND o.status = 'RELEASED'
        JOIN days d ON d.weekday = o.weekday AND e.active_period @> d.day
        LEFT JOIN offering_covers c ON c.offering_id = o.offering_id AND c.day = d.day AND c.decision = 'DROPPED'
        WHERE en.status = 'CONFIRMED' AND e.active_period && daterange(p_first, p_last, '[]') AND (p_students IS NULL OR pl.student_id = ANY(p_students))
        UNION ALL
        SELECT d.day, s.student_id, s.self_module_id, 'SELF', false, 'HELD'
        FROM self_modules s JOIN epochs e ON e.epoch_id = s.epoch_id JOIN days d ON d.weekday = s.weekday AND e.active_period @> d.day
        WHERE s.state = 'APPROVED' AND e.active_period && daterange(p_first, p_last, '[]') AND (p_students IS NULL OR s.student_id = ANY(p_students))),
    special AS (
        SELECT x.day, en.student_id, o.offering_id AS lesson_id, o.special_day_id
        FROM special_enrolments en JOIN special_offerings o ON o.offering_id = en.offering_id AND o.released
        JOIN special_offering_days x ON x.offering_id = o.offering_id AND x.day BETWEEN p_first AND p_last
        WHERE en.status = 'CONFIRMED' AND (p_students IS NULL OR en.student_id = ANY(p_students))),
    -- Each child is asked once for each day that lies in some released special day.
    theirs AS MATERIALIZED (
        SELECT x.day, x.student_id, special_day_of(x.student_id, x.day) AS special_day_id
        FROM (SELECT u.day, u.student_id FROM usual u UNION SELECT s.day, s.student_id FROM special s) x
        WHERE EXISTS (SELECT 1 FROM special_days d WHERE d.released_at IS NOT NULL AND x.day BETWEEN d.first_day AND d.last_day))
    SELECT u.day, u.student_id, u.lesson_id, u.kind, u.trial, u.state
    FROM usual u LEFT JOIN theirs t ON t.day = u.day AND t.student_id = u.student_id WHERE t.special_day_id IS NULL
    UNION ALL
    SELECT s.day, s.student_id, s.lesson_id, 'SPECIAL', false, 'HELD'
    FROM special s JOIN theirs t ON t.day = s.day AND t.student_id = s.student_id AND t.special_day_id = s.special_day_id
$$;

-- What takes place of it: the answer for the day sheet, the check-in, the calendars and the emergency list.
CREATE FUNCTION student_lessons(p_students uuid[], p_first date, p_last date)
RETURNS TABLE (day date, student_id uuid, lesson_id uuid, kind text, trial boolean) LANGUAGE sql STABLE AS $$
    SELECT x.day, x.student_id, x.lesson_id, x.kind, x.trial FROM student_days(p_students, p_first, p_last) x WHERE x.state = 'HELD'
$$;

-- What the team has on the days from p_first to p_last (NULL for everybody), also what does not take place: the one definition behind her week and
-- teacher_lessons. Her offerings with what they do (offering_on), COVERED when somebody stands in while she holds a special offering at that time; those she
-- holds for somebody (stands_in); and her released offerings of released special days.
CREATE FUNCTION teacher_days(p_users uuid[], p_first date, p_last date)
RETURNS TABLE (day date, user_id uuid, lesson_id uuid, kind text, state text, stands_in boolean) LANGUAGE sql STABLE AS $$
    WITH days AS (SELECT g::date AS day, extract(isodow FROM g)::integer AS weekday FROM generate_series(p_first, p_last, interval '1 day') g)
    SELECT d.day, t.user_id, o.offering_id, 'OFFERING', CASE WHEN h.state = 'HELD' AND EXISTS (
               SELECT 1 FROM offering_substitutes c JOIN special_offering_days xd ON xd.day = c.day JOIN special_offerings x ON x.offering_id = xd.offering_id
               JOIN special_days s ON s.special_day_id = x.special_day_id AND s.released_at IS NOT NULL
               JOIN special_offering_teachers xt ON xt.offering_id = x.offering_id AND xt.user_id = t.user_id
               JOIN LATERAL lesson_details(ARRAY[c.offering_id]) l ON l.starts_at < x.ends_at AND x.starts_at < l.ends_at
               WHERE c.offering_id = o.offering_id AND c.day = d.day) THEN 'COVERED' ELSE h.state END, false
    FROM module_offering_teachers t JOIN module_offerings o ON o.offering_id = t.offering_id AND o.status = 'RELEASED' JOIN epochs e ON e.epoch_id = o.epoch_id
    JOIN days d ON d.weekday = o.weekday AND e.active_period @> d.day CROSS JOIN LATERAL (SELECT offering_on(o.offering_id, d.day) AS state) h
    WHERE (p_users IS NULL OR t.user_id = ANY(p_users)) AND e.active_period && daterange(p_first, p_last, '[]')
    UNION ALL
    SELECT c.day, c.user_id, c.offering_id, 'OFFERING', offering_on(c.offering_id, c.day), true
    FROM offering_substitutes c JOIN module_offerings o ON o.offering_id = c.offering_id AND o.status = 'RELEASED'
    WHERE c.day BETWEEN p_first AND p_last AND (p_users IS NULL OR c.user_id = ANY(p_users))
    UNION ALL
    SELECT x.day, t.user_id, o.offering_id, 'SPECIAL', 'HELD', false
    FROM special_offering_teachers t JOIN special_offerings o ON o.offering_id = t.offering_id AND o.released
    JOIN special_days s ON s.special_day_id = o.special_day_id AND s.released_at IS NOT NULL
    JOIN special_offering_days x ON x.offering_id = o.offering_id AND x.day BETWEEN p_first AND p_last
    WHERE p_users IS NULL OR t.user_id = ANY(p_users)
$$;

-- What takes place of it and she holds herself.
CREATE FUNCTION teacher_lessons(p_users uuid[], p_first date, p_last date)
RETURNS TABLE (day date, user_id uuid, lesson_id uuid, kind text) LANGUAGE sql STABLE AS $$
    SELECT x.day, x.user_id, x.lesson_id, x.kind FROM teacher_days(p_users, p_first, p_last) x WHERE x.state = 'HELD'
$$;

-- Whether the released special days of a day together hold for every level at every site of a time grid.
CREATE FUNCTION special_day_covers_grid(p_grid uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT NOT EXISTS (
        SELECT 1 FROM time_grids g LEFT JOIN sites s ON g.site_id IS NULL OR s.site_id = g.site_id LEFT JOIN school_levels l ON g.level_id IS NULL OR l.level_id = g.level_id
        WHERE g.time_grid_id = p_grid AND NOT EXISTS (
            SELECT 1 FROM special_days d JOIN special_day_places x ON x.special_day_id = d.special_day_id
            WHERE d.released_at IS NOT NULL AND p_day BETWEEN d.first_day AND d.last_day AND (x.site_id IS NULL OR x.site_id = s.site_id) AND (x.level_id IS NULL OR x.level_id = l.level_id)))
$$;

-- The fixed blocks of a teacher on the school days of the epochs: those of the default grid and of the grids of her offerings. One takes place unless
-- special_day_covers_grid. The one definition behind her week and her calendar.
CREATE FUNCTION teacher_blocks(p_user uuid, p_first date, p_last date) RETURNS TABLE (day date, window_id uuid, held boolean) LANGUAGE sql STABLE AS $$
    SELECT d.day, w.time_window_id, NOT special_day_covers_grid(w.grid_id, d.day)
    FROM (SELECT x AS day FROM school_days(p_first, p_last) x) d JOIN time_windows w ON w.weekday = extract(isodow FROM d.day)
    WHERE w.kind = 'FIXED' AND w.starts_at < w.ends_at AND EXISTS (SELECT 1 FROM epochs e WHERE e.active_period @> d.day)
      AND w.grid_id IN (SELECT default_time_grid_id()
                        UNION SELECT o.grid_id FROM module_offering_teachers t JOIN module_offerings o ON o.offering_id = t.offering_id
                              WHERE t.user_id = p_user AND o.status = 'RELEASED')
$$;
