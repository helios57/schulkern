-- One table for what was decided about a lesson of a day (REQ-CUST-ACAD-114, REQ-CUST-GOV-102; issue 586): it is dropped, or somebody stands in for one person
-- who holds it. What counts is asked at every read, of lesson_drops and lesson_substitutes: a lesson is dropped until somebody takes it back, a substitute counts
-- while the decision fits.
CREATE TABLE lesson_covers (
    cover_id       uuid        PRIMARY KEY DEFAULT uuidv7(),
    day            date        NOT NULL CHECK (extract(isodow FROM day) BETWEEN 1 AND 5),
    offering_id    uuid        REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    appointment_id uuid        REFERENCES coaching_appointments (appointment_id) ON DELETE CASCADE,
    -- Both NULL: the lesson is dropped.
    replaced_id    uuid        REFERENCES staff_members (member_id) ON DELETE CASCADE,
    member_id      uuid        REFERENCES staff_members (member_id) ON DELETE CASCADE,
    -- The school admin decided it because the teacher is at a special day; without it, it is an entry of the view *Team*.
    special        boolean     NOT NULL,
    -- The special day because of which it was dropped, as long as there is one.
    special_day_id uuid        REFERENCES special_days (special_day_id) ON DELETE SET NULL,
    -- The time of the lesson at the decision: at another time nobody stands in.
    starts_at      time,
    ends_at        time,
    entered_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    entered_at     timestamptz NOT NULL,
    CHECK (num_nonnulls(offering_id, appointment_id) = 1),
    CHECK (num_nonnulls(replaced_id, member_id) IN (0, 2)),
    CHECK (member_id <> replaced_id),
    CHECK (special OR member_id IS NOT NULL),
    CHECK (NOT special OR offering_id IS NOT NULL),
    CHECK (special_day_id IS NULL OR member_id IS NULL),
    UNIQUE NULLS NOT DISTINCT (offering_id, appointment_id, day, replaced_id)
);
CREATE INDEX lesson_covers_day_idx ON lesson_covers (day);
CREATE INDEX lesson_covers_appointment_idx ON lesson_covers (appointment_id);
CREATE INDEX lesson_covers_member_idx ON lesson_covers (member_id, day);
CREATE INDEX lesson_covers_replaced_idx ON lesson_covers (replaced_id);
CREATE INDEX lesson_covers_entered_idx ON lesson_covers (entered_by);
CREATE INDEX lesson_covers_special_day_idx ON lesson_covers (special_day_id);
COMMENT ON TABLE lesson_covers IS 'retention: OPERATIONAL (until its school year is over)';

-- Whether somebody works at the school on a day: onsite.WorkersOn for one person (a test keeps the two alike). 508 are the staff roles but the data protection's.
CREATE FUNCTION staff_works_on(p_member uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM staff_members m LEFT JOIN users u ON u.user_id = m.user_id
                   WHERE m.member_id = p_member AND (m.last_day IS NULL OR m.last_day >= p_day)
                     AND (m.user_id IS NULL OR u.status <> 'LOCKED' AND roles_at(u.user_id, u.roles, (p_day + time '12:00') AT TIME ZONE 'Europe/Zurich') & 508 <> 0
                          AND NOT EXISTS (SELECT 1 FROM staff_exits x WHERE x.user_id = u.user_id AND x.state = 'PLANNED' AND x.last_day < p_day)))
$$;

-- The released special day because of which a teacher of an offering of the epoch (NULL: any of them) is away at its time on a day; NULL for none.
CREATE FUNCTION special_day_clash(p_offering uuid, p_user uuid, p_day date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT s.special_day_id
    FROM special_offering_days xd JOIN special_offerings x ON x.offering_id = xd.offering_id
    JOIN special_days s ON s.special_day_id = x.special_day_id AND s.released_at IS NOT NULL
    JOIN special_offering_teachers xt ON xt.offering_id = x.offering_id
    JOIN module_offering_teachers t ON t.offering_id = p_offering AND t.user_id = xt.user_id
    JOIN LATERAL lesson_details(ARRAY[p_offering]) l ON l.starts_at < x.ends_at AND x.starts_at < l.ends_at
    WHERE xd.day = p_day AND (p_user IS NULL OR xt.user_id = p_user) ORDER BY 1 LIMIT 1
$$;

-- What stands: the entries of the view *Team*, and what was decided for the teachers who are away at that time. The decisions about offerings nobody is away
-- from any more, or whose substitute has no row of the staff, end here.
INSERT INTO staff_members (user_id, updated_at)
    SELECT DISTINCT x.user_id, c.decided_at FROM offering_covers c
    CROSS JOIN LATERAL (SELECT c.substitute_id AS user_id UNION SELECT t.user_id FROM module_offering_teachers t WHERE t.offering_id = c.offering_id) x
    WHERE c.decision = 'SUBSTITUTE'
    ON CONFLICT (user_id) DO NOTHING;
INSERT INTO lesson_covers (day, offering_id, replaced_id, member_id, special, starts_at, ends_at, entered_by, entered_at)
    SELECT c.day, c.offering_id, r.member_id, m.member_id, true, c.starts_at, c.ends_at, c.decided_by, c.decided_at
    FROM offering_covers c JOIN module_offering_teachers t ON t.offering_id = c.offering_id AND t.user_id <> c.substitute_id
    JOIN staff_members r ON r.user_id = t.user_id JOIN staff_members m ON m.user_id = c.substitute_id
    WHERE c.decision = 'SUBSTITUTE' AND extract(isodow FROM c.day) BETWEEN 1 AND 5 AND special_day_clash(c.offering_id, t.user_id, c.day) IS NOT NULL;
INSERT INTO lesson_covers (day, offering_id, special, special_day_id, starts_at, ends_at, entered_by, entered_at)
    SELECT c.day, c.offering_id, true, c.special_day_id, c.starts_at, c.ends_at, c.decided_by, c.decided_at
    FROM offering_covers c WHERE c.decision = 'DROPPED' AND extract(isodow FROM c.day) BETWEEN 1 AND 5;
INSERT INTO lesson_covers (day, offering_id, appointment_id, replaced_id, member_id, special, starts_at, ends_at, entered_by, entered_at)
    SELECT day, offering_id, appointment_id, replaced_id, member_id, false, starts_at, ends_at, entered_by, entered_at FROM day_substitutions
    ON CONFLICT DO NOTHING;

-- The usual offerings that are dropped on a day: as long as there is the lesson on that day, whatever becomes of the special day, the time or the teacher, because
-- the children were told so. The school admin takes it back.
CREATE VIEW lesson_drops AS
    SELECT c.offering_id, c.day
    FROM lesson_covers c JOIN module_offerings o ON o.offering_id = c.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
    WHERE c.member_id IS NULL AND o.status = 'RELEASED' AND o.weekday = extract(isodow FROM c.day) AND e.active_period @> c.day;

-- As in 0650, with lesson_drops.
CREATE OR REPLACE FUNCTION offering_on(p_offering uuid, p_day date) RETURNS text LANGUAGE sql STABLE AS $$
    SELECT CASE
        WHEN EXISTS (SELECT 1 FROM lesson_drops c WHERE c.offering_id = p_offering AND c.day = p_day) THEN 'DROPPED'
        WHEN NOT EXISTS (SELECT 1 FROM special_days d WHERE d.released_at IS NOT NULL AND p_day BETWEEN d.first_day AND d.last_day) THEN 'HELD'
        WHEN NOT EXISTS (SELECT 1 FROM enrolments en WHERE en.offering_id = p_offering AND en.status = 'CONFIRMED') THEN
            CASE WHEN EXISTS (SELECT 1 FROM special_days d JOIN module_offerings o ON o.offering_id = p_offering AND o.epoch_id = d.epoch_id
                              WHERE d.released_at IS NOT NULL AND p_day BETWEEN d.first_day AND d.last_day AND special_day_covers(d.special_day_id, p_offering))
                 THEN 'DROPPED' ELSE 'HELD' END
        WHEN EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
                     WHERE en.offering_id = p_offering AND en.status = 'CONFIRMED' AND special_day_of(pl.student_id, p_day) IS NULL) THEN 'HELD'
        ELSE 'AWAY' END
$$;

-- Whether somebody stands in as it was decided: while the lesson takes place at the time it had at the decision, the person replaced still holds it, and
-- whoever stands in works at the school that day and does not hold it herself; for a decision of a special day also only while the person replaced is at a
-- special day then, and a teacher stands in. A function, so that a query on a day without a decision does not plan all of this.
CREATE FUNCTION lesson_cover_counts(p_cover uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT p.member_id IS NOT NULL AND staff_works_on(p.member_id, p.day) AND CASE WHEN p.offering_id IS NOT NULL THEN
        offering_on(p.offering_id, p.day) = 'HELD' AND EXISTS (
            SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id AND e.active_period @> p.day
            JOIN module_offering_teachers t ON t.offering_id = o.offering_id JOIN staff_members r ON r.member_id = p.replaced_id AND r.user_id = t.user_id
            JOIN LATERAL lesson_details(ARRAY[p.offering_id]) l ON l.starts_at IS NOT DISTINCT FROM p.starts_at AND l.ends_at IS NOT DISTINCT FROM p.ends_at
            WHERE o.offering_id = p.offering_id AND o.status = 'RELEASED' AND o.weekday = extract(isodow FROM p.day)
              AND (NOT p.special OR special_day_clash(p.offering_id, r.user_id, p.day) IS NOT NULL))
        AND NOT EXISTS (SELECT 1 FROM module_offering_teachers x JOIN staff_members m ON m.user_id = x.user_id
                        WHERE x.offering_id = p.offering_id AND m.member_id = p.member_id)
        AND (NOT p.special OR EXISTS (SELECT 1 FROM users u JOIN staff_members m ON m.user_id = u.user_id
             WHERE m.member_id = p.member_id AND roles_at(u.user_id, u.roles, (p.day + time '12:00') AT TIME ZONE 'Europe/Zurich') & 4 <> 0))
    ELSE EXISTS (
        SELECT 1 FROM coaching_appointments a JOIN staff_members r ON r.member_id = p.replaced_id AND r.user_id = a.coach_user_id
        LEFT JOIN time_windows w ON w.time_window_id = a.window_id
        WHERE a.appointment_id = p.appointment_id AND a.weekday = extract(isodow FROM p.day)
          AND a.first_day <= p.day AND (a.last_day IS NULL OR a.last_day >= p.day) AND (a.repeat <> 'BIWEEKLY' OR (p.day - a.first_day) % 14 = 0)
          AND coalesce(a.starts_at, w.starts_at) IS NOT DISTINCT FROM p.starts_at AND coalesce(a.ends_at, w.ends_at) IS NOT DISTINCT FROM p.ends_at)
    END
    FROM lesson_covers p WHERE p.cover_id = p_cover
$$;

-- Who stands in for whom at which lesson of a day: the one source for every reader. user_id is NULL for somebody without a login.
DROP VIEW lesson_substitutes;
CREATE VIEW lesson_substitutes AS
    SELECT coalesce(c.offering_id, c.appointment_id) AS lesson_id, c.day, r.user_id AS replaced_id, coalesce(m.user_id, m.member_id) AS person_id, m.user_id, c.special
    FROM lesson_covers c JOIN staff_members m ON m.member_id = c.member_id JOIN staff_members r ON r.member_id = c.replaced_id
    WHERE lesson_cover_counts(c.cover_id);

-- As in 0650: the special day because of which an offering of the epoch is not as usual on a day, first the one a teacher of hers is at by a decision.
CREATE OR REPLACE FUNCTION special_day_behind(p_offering uuid, p_day date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce(
        (SELECT special_day_clash(p_offering, NULL, p_day) WHERE EXISTS (SELECT 1 FROM lesson_drops c WHERE c.offering_id = p_offering AND c.day = p_day)
            OR EXISTS (SELECT 1 FROM lesson_substitutes c WHERE c.lesson_id = p_offering AND c.day = p_day AND c.special)),
        (SELECT d.special_day_id FROM lesson_covers c JOIN special_days d ON d.special_day_id = c.special_day_id AND d.released_at IS NOT NULL
         WHERE c.offering_id = p_offering AND c.day = p_day AND p_day BETWEEN d.first_day AND d.last_day),
        (SELECT x.special FROM (SELECT special_day_of(pl.student_id, p_day) AS special FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
                                WHERE en.offering_id = p_offering AND en.status = 'CONFIRMED') x WHERE x.special IS NOT NULL ORDER BY 1 LIMIT 1),
        (SELECT d.special_day_id FROM special_days d WHERE d.released_at IS NOT NULL AND p_day BETWEEN d.first_day AND d.last_day
           AND special_day_covers(d.special_day_id, p_offering) ORDER BY 1 LIMIT 1))
$$;

-- As in 0650, with lesson_drops.
CREATE OR REPLACE FUNCTION student_days(p_students uuid[], p_first date, p_last date)
RETURNS TABLE (day date, student_id uuid, lesson_id uuid, kind text, trial boolean, state text) LANGUAGE sql STABLE AS $$
    WITH days AS (SELECT g::date AS day, extract(isodow FROM g)::integer AS weekday FROM generate_series(p_first, p_last, interval '1 day') g),
    usual AS (
        SELECT d.day, pl.student_id, o.offering_id AS lesson_id, 'OFFERING' AS kind, en.trial, CASE WHEN c.offering_id IS NULL THEN 'HELD' ELSE 'DROPPED' END AS state
        FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN epochs e ON e.epoch_id = pl.epoch_id
        JOIN module_offerings o ON o.offering_id = en.offering_id AND o.status = 'RELEASED'
        JOIN days d ON d.weekday = o.weekday AND e.active_period @> d.day
        LEFT JOIN lesson_drops c ON c.offering_id = o.offering_id AND c.day = d.day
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

-- As in 0660: whoever stands in has the lesson while the entry counts.
CREATE OR REPLACE FUNCTION teacher_days(p_users uuid[], p_first date, p_last date)
RETURNS TABLE (day date, user_id uuid, lesson_id uuid, kind text, state text, stands_in boolean) LANGUAGE sql STABLE AS $$
    WITH days AS (SELECT g::date AS day, extract(isodow FROM g)::integer AS weekday FROM generate_series(p_first, p_last, interval '1 day') g),
    covered AS MATERIALIZED (SELECT DISTINCT c.lesson_id, c.day, c.replaced_id FROM lesson_substitutes c WHERE c.day BETWEEN p_first AND p_last)
    SELECT d.day, t.user_id, o.offering_id, 'OFFERING', CASE WHEN h.state = 'HELD' AND EXISTS (
               SELECT 1 FROM covered c WHERE c.lesson_id = o.offering_id AND c.day = d.day AND c.replaced_id = t.user_id) THEN 'COVERED' ELSE h.state END, false
    FROM module_offering_teachers t JOIN module_offerings o ON o.offering_id = t.offering_id AND o.status = 'RELEASED' JOIN epochs e ON e.epoch_id = o.epoch_id
    JOIN days d ON d.weekday = o.weekday AND e.active_period @> d.day CROSS JOIN LATERAL (SELECT offering_on(o.offering_id, d.day) AS state) h
    WHERE (p_users IS NULL OR t.user_id = ANY(p_users)) AND e.active_period && daterange(p_first, p_last, '[]')
    UNION ALL
    SELECT DISTINCT c.day, c.user_id, c.lesson_id, 'OFFERING', 'HELD', true
    FROM lesson_substitutes c JOIN module_offerings o ON o.offering_id = c.lesson_id
    WHERE c.day BETWEEN p_first AND p_last AND c.user_id IS NOT NULL AND (p_users IS NULL OR c.user_id = ANY(p_users))
    UNION ALL
    SELECT x.day, t.user_id, o.offering_id, 'SPECIAL', 'HELD', false
    FROM special_offering_teachers t JOIN special_offerings o ON o.offering_id = t.offering_id AND o.released
    JOIN special_days s ON s.special_day_id = o.special_day_id AND s.released_at IS NOT NULL
    JOIN special_offering_days x ON x.offering_id = o.offering_id AND x.day BETWEEN p_first AND p_last
    WHERE p_users IS NULL OR t.user_id = ANY(p_users)
$$;

DROP VIEW offering_substitutes;
DROP TABLE offering_covers;
DROP TABLE day_substitutions;

-- The notices that somebody who stood in has left are told no more: Params.After, field 2 of the payload, is "gone", with its tag and its length before it.
DELETE FROM notifications WHERE kind = 'epochs.special_open' OR kind = 'epochs.substitute' AND position('\x1204676f6e65'::bytea IN payload) > 0;
