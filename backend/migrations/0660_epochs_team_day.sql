-- 0660_epochs_team_day: the view *Team* of the day sheet (#565; REQ-CUST-GOV-100 to -103; UJ-17.S245 to S249, E245 to E248).

-- *Nicht da* at a member of the team: a mark that the view *Team* shows and nothing else reads. It is no absence of the staff plan (staff_absences): the
-- list of who is at the school, the lunch, the alarm and the pay do not know it. No times: the whole day.
CREATE TABLE team_away_marks (
    mark_id   uuid        PRIMARY KEY DEFAULT uuidv7(),
    day       date        NOT NULL,
    member_id uuid        NOT NULL REFERENCES staff_members (member_id) ON DELETE CASCADE,
    starts_at time,
    ends_at   time,
    marked_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    marked_at timestamptz NOT NULL,
    CHECK (CASE WHEN starts_at IS NULL THEN ends_at IS NULL ELSE ends_at IS NOT NULL AND starts_at < ends_at END),
    UNIQUE NULLS NOT DISTINCT (member_id, day, starts_at)
);
CREATE INDEX team_away_marks_day_idx ON team_away_marks (day);
CREATE INDEX team_away_marks_marked_idx ON team_away_marks (marked_by);
COMMENT ON TABLE team_away_marks IS 'retention: OPERATIONAL (until its school year is over)';

-- Who stands in on one day for one person at one offering or one coaching: two who are away can each have a substitute. The reason is no column on purpose.
CREATE TABLE day_substitutions (
    substitution_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    day             date        NOT NULL CHECK (extract(isodow FROM day) BETWEEN 1 AND 5),
    offering_id     uuid        REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    appointment_id  uuid        REFERENCES coaching_appointments (appointment_id) ON DELETE CASCADE,
    replaced_id     uuid        NOT NULL REFERENCES staff_members (member_id) ON DELETE CASCADE,
    member_id       uuid        NOT NULL REFERENCES staff_members (member_id) ON DELETE CASCADE,
    entered_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    entered_at      timestamptz NOT NULL,
    -- The time the lesson had when whoever stands in was last told.
    starts_at       time,
    ends_at         time,
    CHECK (num_nonnulls(offering_id, appointment_id) = 1),
    CHECK (member_id <> replaced_id),
    UNIQUE (offering_id, day, replaced_id),
    UNIQUE (appointment_id, day, replaced_id)
);
CREATE INDEX day_substitutions_day_idx ON day_substitutions (day);
CREATE INDEX day_substitutions_member_idx ON day_substitutions (member_id, day);
CREATE INDEX day_substitutions_replaced_idx ON day_substitutions (replaced_id);
CREATE INDEX day_substitutions_entered_idx ON day_substitutions (entered_by);
COMMENT ON TABLE day_substitutions IS 'retention: OPERATIONAL (until its school year is over)';

-- *Notizen für diesen Tag*: one text per day, site and level, written by the office. No site or level: the school has none.
CREATE TABLE team_day_notes (
    day         date        NOT NULL,
    site_id     uuid        REFERENCES sites (site_id) ON DELETE CASCADE,
    level_id    uuid        REFERENCES school_levels (level_id) ON DELETE CASCADE,
    note        text        NOT NULL CHECK (char_length(note) <= 500),
    row_version bigint      NOT NULL DEFAULT 1,
    updated_at  timestamptz NOT NULL,
    UNIQUE NULLS NOT DISTINCT (day, site_id, level_id)
);
CREATE INDEX team_day_notes_site_idx ON team_day_notes (site_id);
CREATE INDEX team_day_notes_level_idx ON team_day_notes (level_id);
COMMENT ON TABLE team_day_notes IS 'retention: OPERATIONAL (until its school year is over)';

-- The short note of a person in her own row of a day; the whole team reads it. An empty text stays as a row, so its version goes on.
CREATE TABLE team_person_notes (
    day         date        NOT NULL,
    user_id     uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    note        text        NOT NULL CHECK (char_length(note) <= 120),
    row_version bigint      NOT NULL DEFAULT 1,
    updated_at  timestamptz NOT NULL,
    PRIMARY KEY (user_id, day)
);
CREATE INDEX team_person_notes_day_idx ON team_person_notes (day);
COMMENT ON TABLE team_person_notes IS 'retention: OPERATIONAL (until its school year is over)';

-- Who stands in for whom at which lesson of a day: the one source for every reader. There are two ways to enter it: the decision about a usual offering on
-- the days of a special day (offering_covers, for each of its teachers who holds a special offering at that time; special), and the entry of the view *Team*
-- (day_substitutions). A decision goes before an entry for the same person. user_id is NULL for somebody without a login.
CREATE VIEW lesson_substitutes AS
    WITH decided AS (
        SELECT c.offering_id AS lesson_id, c.day, t.user_id AS replaced_id, c.user_id AS person_id
        FROM offering_substitutes c JOIN module_offering_teachers t ON t.offering_id = c.offering_id AND t.user_id <> c.user_id
        WHERE EXISTS (SELECT 1 FROM special_offering_days xd JOIN special_offerings x ON x.offering_id = xd.offering_id
                      JOIN special_days s ON s.special_day_id = x.special_day_id AND s.released_at IS NOT NULL
                      JOIN special_offering_teachers xt ON xt.offering_id = x.offering_id AND xt.user_id = t.user_id
                      JOIN LATERAL lesson_details(ARRAY[c.offering_id]) l ON l.starts_at < x.ends_at AND x.starts_at < l.ends_at
                      WHERE xd.day = c.day))
    SELECT d.lesson_id, d.day, d.replaced_id, d.person_id, d.person_id AS user_id, true AS special FROM decided d
    UNION ALL
    SELECT coalesce(s.offering_id, s.appointment_id), s.day, coalesce(r.user_id, r.member_id), coalesce(m.user_id, m.member_id), m.user_id, false
    FROM day_substitutions s JOIN staff_members m ON m.member_id = s.member_id JOIN staff_members r ON r.member_id = s.replaced_id
    WHERE NOT EXISTS (SELECT 1 FROM decided d WHERE d.lesson_id = s.offering_id AND d.day = s.day AND d.replaced_id = r.user_id);

-- As in 0650, with both ways to stand in: COVERED is a teacher for whom somebody does (lesson_substitutes), and whoever stands in has the lesson.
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
    SELECT c.day, c.user_id, c.offering_id, 'OFFERING', offering_on(c.offering_id, c.day), true
    FROM (SELECT x.offering_id, x.day, x.user_id FROM offering_substitutes x WHERE x.day BETWEEN p_first AND p_last
          UNION SELECT x.lesson_id, x.day, x.user_id FROM lesson_substitutes x WHERE x.day BETWEEN p_first AND p_last AND NOT x.special AND x.user_id IS NOT NULL) c
    JOIN module_offerings o ON o.offering_id = c.offering_id AND o.status = 'RELEASED'
    WHERE p_users IS NULL OR c.user_id = ANY(p_users)
    UNION ALL
    SELECT x.day, t.user_id, o.offering_id, 'SPECIAL', 'HELD', false
    FROM special_offering_teachers t JOIN special_offerings o ON o.offering_id = t.offering_id AND o.released
    JOIN special_days s ON s.special_day_id = o.special_day_id AND s.released_at IS NOT NULL
    JOIN special_offering_days x ON x.offering_id = o.offering_id AND x.day BETWEEN p_first AND p_last
    WHERE p_users IS NULL OR t.user_id = ANY(p_users)
$$;
