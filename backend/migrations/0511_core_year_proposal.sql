-- 0511_core_year_proposal: which school year is today's, and what the next one looks like while the school prepares it (slice 11A.2a;
-- REQ-CUST-ACAD-080, REQ-CUST-ACAD-081, REQ-CUST-GOV-062, REQ-CUST-GOV-063; ADR-31; docs/architecture/SCHOOL-YEAR.md §2, §3; UJ-07.S3, E22,
-- E23, E29). Every day is a parameter from the injected clock.

-- The school years that exist for everybody but whoever prepares the next one. Every question about the year of today, the year that comes
-- or the one that ended last reads this view; academic_years itself is read only where a test (core/schoolyear) lists the reason. released_on is
-- NULL for the first year of an installation.
CREATE VIEW released_years AS
    SELECT academic_year_id, name, period, (released_at AT TIME ZONE 'Europe/Zurich')::date AS released_on FROM academic_years WHERE year_released(academic_year_id);

-- The settings of the preparation. last_grade: whoever is in it or above finishes the school. coach_on_level_change: whether a child who
-- changes the level keeps her own coach. preparation_readers: who reads the preparation besides the office. check_weeks and
-- release_wait_minutes belong to the slices 11A.2f and 11A.2d.
ALTER TABLE school_settings
    ADD COLUMN last_grade            smallint NOT NULL DEFAULT 11 CHECK (last_grade BETWEEN 0 AND 12),
    ADD COLUMN coach_on_level_change text     NOT NULL DEFAULT 'KEEP' CHECK (coach_on_level_change IN ('KEEP', 'OPEN')),
    ADD COLUMN preparation_readers   text     NOT NULL DEFAULT 'OFFICE' CHECK (preparation_readers IN ('OFFICE', 'STAFF')),
    ADD COLUMN check_weeks           boolean  NOT NULL DEFAULT true,
    ADD COLUMN release_wait_minutes  integer  NOT NULL DEFAULT 30 CHECK (release_wait_minutes BETWEEN 0 AND 1440);

-- places: how many children a class should have at most (NULL: nobody said). copied_from: the class of the year before it was copied from.
ALTER TABLE classes
    ADD COLUMN places      smallint CHECK (places > 0),
    ADD COLUMN copied_from uuid REFERENCES classes (class_id) ON DELETE SET NULL;
CREATE INDEX classes_copied_from_idx ON classes (copied_from);

-- Where the children of a class who reach a grade go in the year that is prepared; to_class_id NULL: child by child. Written when the year is
-- created, so nothing that happens in the current year moves a group silently: proposed_class_id is what the rule said then, and a
-- difference is shown. arose: the group came up later, by a change of the current year (year_groups_arise), and is new until somebody confirms it.
CREATE TABLE year_class_moves (
    academic_year_id  uuid        NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    from_class_id     uuid        NOT NULL REFERENCES classes (class_id) ON DELETE CASCADE,
    new_grade         smallint    NOT NULL CHECK (new_grade BETWEEN 0 AND 12),
    to_class_id       uuid        REFERENCES classes (class_id) ON DELETE SET NULL,
    proposed_class_id uuid        REFERENCES classes (class_id) ON DELETE SET NULL,
    set_by            uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    set_at            timestamptz,
    arose             boolean     NOT NULL DEFAULT false,
    row_version       bigint      NOT NULL DEFAULT 1,
    PRIMARY KEY (academic_year_id, from_class_id, new_grade)
);
CREATE INDEX year_class_moves_from_idx ON year_class_moves (from_class_id);
CREATE INDEX year_class_moves_to_idx ON year_class_moves (to_class_id);
CREATE INDEX year_class_moves_proposed_idx ON year_class_moves (proposed_class_id);
COMMENT ON TABLE year_class_moves IS 'retention: NONE (classes and grades, no personal data)';

-- The last school day of the year before; NULL for the first year. Whoever is enrolled on it is what the next year is prepared from.
CREATE FUNCTION year_base_day(p_year uuid) RETURNS date LANGUAGE sql STABLE AS $$
    SELECT max(upper(b.period)) - 1 FROM academic_years b JOIN academic_years y ON y.academic_year_id = p_year AND lower(b.period) < lower(y.period)
$$;

-- Whether a staff member still works at the school on a day, as far as a planned exit says.
CREATE FUNCTION staff_goes_before(p_user uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM staff_exits x WHERE x.user_id = p_user AND x.state = 'PLANNED' AND x.last_day < p_day)
$$;

-- The rule for a group: the children of p_from who reach p_grade stay in their class while somebody in it has that grade or a higher one;
-- else they go to the one class of the same site where children have it; with several of them or none nobody knows (NULL).
CREATE FUNCTION proposed_class(p_year uuid, p_from uuid, p_grade integer) RETURNS uuid LANGUAGE sql STABLE AS $$
    WITH next AS (
        SELECT c.class_id, c.copied_from, coalesce(f.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)) AS site_id,
               EXISTS (SELECT 1 FROM student_enrollments e WHERE e.class_id = c.copied_from AND e.active_period @> year_base_day(p_year) AND e.grade >= p_grade) AS holds,
               EXISTS (SELECT 1 FROM student_enrollments e WHERE e.class_id = c.copied_from AND e.active_period @> year_base_day(p_year) AND e.grade = p_grade) AS has
        FROM classes c JOIN classes f ON f.class_id = c.copied_from
        WHERE c.academic_year_id = p_year AND c.archived_at IS NULL)
    SELECT coalesce((SELECT class_id FROM next WHERE copied_from = p_from AND holds),
                    (SELECT min(n.class_id::text)::uuid FROM next n
                     WHERE n.has AND n.site_id IS NOT DISTINCT FROM (SELECT coalesce(site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)) FROM classes WHERE class_id = p_from)
                     HAVING count(*) = 1))
$$;

-- Who is in a school year. A released year: the enrolments in its classes that hold on p_day. A year in preparation: the proposal, for
-- everybody who is enrolled on the last day of the year before and everybody whose entry falls into the new year. This is the one place that
-- answers it: every list, the numbers and the release read it.
--   state       STAYS, FINISHES (in the last grade: not in the new year) or ENTERS
--   from_*      class, grade and level on the last day of the year before (NULL for ENTERS and in a released year)
--   class_id    NULL: open, or not in the year
--   own_coach   the coach of her own; coach the one she has with it, else the class teacher
--   coach_lost  why an own coach is gone: EXIT, ROLE or LEVEL
--   new_group   her group did not exist when the year was created
CREATE FUNCTION year_enrolments(p_year uuid, p_day date) RETURNS TABLE (
    student_id uuid, state text, from_class_id uuid, from_grade integer, from_level_id uuid, grade integer, class_id uuid, level_id uuid,
    level_by_hand boolean, own_coach uuid, coach uuid, coach_lost text, first_day date, new_group boolean
) LANGUAGE sql STABLE AS $$
    SELECT e.student_id, 'STAYS', NULL::uuid, NULL::integer, NULL::uuid, e.grade::integer, e.class_id, student_level_id(e.student_id, p_day, p_day),
           student_hand_level_id(e.student_id, p_day, p_day) IS NOT NULL, e.coach_user_id, coalesce(e.coach_user_id, c.class_teacher_user_id), NULL::text,
           lower(e.active_period), false
    FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
    WHERE year_released(p_year) AND c.academic_year_id = p_year AND e.active_period @> p_day
    UNION ALL
    SELECT x.student_id, x.state, x.from_class_id, x.from_grade, x.from_level_id, x.grade, x.class_id, x.level_id, x.level_by_hand, x.kept,
           coalesce(x.kept, t.class_teacher_user_id), CASE WHEN x.kept IS NULL AND x.had IS NOT NULL AND x.state = 'STAYS' THEN x.lost END, x.first_day, x.new_group
    FROM (
        SELECT p.*, CASE WHEN p.state = 'STAYS' AND p.lost IS NULL THEN p.had END AS kept
        FROM (
            SELECT g.student_id, g.state, g.from_class_id, g.from_grade, g.from_level_id, g.grade, g.first_day, g.had, g.level_by_hand, g.level_id,
                   CASE WHEN g.state = 'STAYS' THEN CASE WHEN m.from_class_id IS NOT NULL THEN m.to_class_id ELSE proposed_class(p_year, g.from_class_id, g.grade) END END AS class_id,
                   g.state = 'STAYS' AND (m.from_class_id IS NULL OR m.arose AND m.set_at IS NULL) AS new_group,
                   CASE WHEN g.had IS NULL THEN NULL
                        WHEN staff_goes_before(g.had, g.first_day) THEN 'EXIT'
                        WHEN NOT may_coach(g.had) THEN 'ROLE'
                        WHEN g.level_id IS DISTINCT FROM g.from_level_id AND s.coach_on_level_change = 'OPEN' THEN 'LEVEL' END AS lost
            FROM (
                SELECT b.*, CASE WHEN b.state = 'FINISHES' THEN b.from_level_id ELSE coalesce(b.kept_level, b.grade_level) END AS level_id,
                       b.state = 'STAYS' AND b.kept_level IS NOT NULL AS level_by_hand
                FROM (
                    SELECT e.student_id, e.class_id AS from_class_id, e.grade::integer AS from_grade, e.coach_user_id AS had, lower(y.period) AS first_day,
                           CASE WHEN e.grade >= cfg.last_grade THEN 'FINISHES' ELSE 'STAYS' END AS state,
                           CASE WHEN e.grade >= cfg.last_grade THEN e.grade::integer ELSE e.grade + 1 END AS grade,
                           student_level_id(e.student_id, d.day, d.day) AS from_level_id,
                           (SELECT l.level_id FROM school_levels l WHERE e.grade + 1 BETWEEN l.grade_from AND l.grade_to) AS grade_level,
                           -- A level by hand goes on while it stands above the level of the new grade: nobody falls back.
                           (SELECT l.level_id FROM school_levels l WHERE l.level_id = student_hand_level_id(e.student_id, d.day, d.day) AND l.grade_from > e.grade + 1) AS kept_level
                    FROM academic_years y CROSS JOIN LATERAL (SELECT year_base_day(y.academic_year_id) AS day) d CROSS JOIN school_settings cfg
                    JOIN student_enrollments e ON e.active_period @> d.day
                    WHERE y.academic_year_id = p_year AND NOT year_released(p_year)) b) g
            CROSS JOIN school_settings s
            LEFT JOIN year_class_moves m ON m.academic_year_id = p_year AND m.from_class_id = g.from_class_id AND m.new_grade = g.grade) p) x
    LEFT JOIN classes t ON t.class_id = x.class_id
    UNION ALL
    SELECT n.student_id, 'ENTERS', NULL, NULL, NULL, n.grade::integer, c.class_id, (SELECT l.level_id FROM school_levels l WHERE n.grade BETWEEN l.grade_from AND l.grade_to),
           false, n.coach_user_id, coalesce(n.coach_user_id, c.class_teacher_user_id), NULL, greatest(n.first_day, lower(y.period)), false
    FROM student_entries n JOIN academic_years y ON y.academic_year_id = p_year AND NOT year_released(p_year)
         AND n.first_day < upper(y.period) AND n.first_day > year_base_day(p_year)
    LEFT JOIN classes c ON c.class_id = n.class_id AND c.academic_year_id = p_year
$$;

-- Prepares a school year that is not released: copies the classes of the year before (without a class teacher who goes before the first day)
-- and settles where each group goes. A class of the same name that exists already stays as it is; a second call adds only what is missing.
CREATE FUNCTION prepare_year(p_year uuid) RETURNS void LANGUAGE sql AS $$
    INSERT INTO classes (academic_year_id, name, site_id, class_teacher_user_id, from_import, places, copied_from)
    SELECT p_year, c.name, c.site_id, CASE WHEN staff_goes_before(c.class_teacher_user_id, lower(y.period)) THEN NULL ELSE c.class_teacher_user_id END,
           c.from_import, c.places, c.class_id
    FROM classes c JOIN academic_years b ON b.academic_year_id = c.academic_year_id JOIN academic_years y ON y.academic_year_id = p_year
    WHERE NOT year_released(p_year) AND c.archived_at IS NULL AND b.period @> year_base_day(p_year)
      AND NOT EXISTS (SELECT 1 FROM classes k WHERE k.academic_year_id = p_year AND k.copied_from = c.class_id)
    ON CONFLICT (academic_year_id, name) DO UPDATE SET copied_from = EXCLUDED.copied_from WHERE classes.copied_from IS NULL;

    INSERT INTO year_class_moves (academic_year_id, from_class_id, new_grade, to_class_id, proposed_class_id)
    SELECT p_year, g.class_id, g.grade, proposed_class(p_year, g.class_id, g.grade), proposed_class(p_year, g.class_id, g.grade)
    FROM (SELECT DISTINCT e.class_id, e.grade + 1 AS grade FROM student_enrollments e CROSS JOIN school_settings s
          WHERE NOT year_released(p_year) AND e.active_period @> year_base_day(p_year) AND e.grade < s.last_grade) g
    ON CONFLICT DO NOTHING;
$$;

-- A group that comes up while the year is prepared gets its row with the transaction that brought it, so it does not move silently either: whatever changes
-- an enrolment of the current year (a page, an import, a job) ends here. It is worked out at the end, when every child of the import stands where she
-- belongs, whatever the order in which they were written. It costs nothing while no year is in preparation.
CREATE FUNCTION year_groups_arise() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO year_class_moves (academic_year_id, from_class_id, new_grade, to_class_id, proposed_class_id, arose)
    SELECT g.year, g.class_id, g.grade, p.class_id, p.class_id, true
    FROM (SELECT y.academic_year_id AS year, e.class_id, e.grade + 1 AS grade
          FROM academic_years y CROSS JOIN school_settings s
          JOIN student_enrollments e ON e.student_id = NEW.student_id AND e.class_id = NEW.class_id AND e.active_period @> year_base_day(y.academic_year_id) AND e.grade < s.last_grade
          WHERE NOT year_released(y.academic_year_id)) g
    CROSS JOIN LATERAL (SELECT proposed_class(g.year, g.class_id, g.grade) AS class_id) p
    WHERE NOT EXISTS (SELECT 1 FROM year_class_moves m WHERE m.academic_year_id = g.year AND m.from_class_id = g.class_id AND m.new_grade = g.grade)
    ON CONFLICT DO NOTHING;
    RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER student_enrollments_groups AFTER INSERT OR UPDATE ON student_enrollments DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION year_groups_arise();

-- What an installation has prepared of its next year so far (slice 1D.19).
SELECT prepare_year(academic_year_id) FROM academic_years WHERE NOT year_released(academic_year_id);

-- The school days (0406): none in a year in preparation, also not after its first day. The rides (0407) and everybody else ask here.
CREATE OR REPLACE FUNCTION school_days(p_first date, p_last date) RETURNS SETOF date LANGUAGE sql STABLE AS $$
    SELECT d::date FROM generate_series(p_first, p_last, interval '1 day') d
    WHERE extract(isodow FROM d) < 6
      AND EXISTS (SELECT 1 FROM released_years y WHERE y.period @> d::date)
      AND NOT EXISTS (SELECT 1 FROM school_holidays x WHERE d::date BETWEEN x.first_day AND x.last_day)
$$;

-- The day whose enrolments the communication asks for (0235): a year in preparation does not exist for it.
CREATE OR REPLACE FUNCTION school_day(today date) RETURNS date LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN EXISTS (SELECT 1 FROM released_years WHERE period @> today) THEN today
                ELSE coalesce((SELECT min(lower(period)) FROM released_years WHERE lower(period) > today),
                              (SELECT max(upper(period)) - 1 FROM released_years), today) END
$$;
CREATE OR REPLACE FUNCTION photo_reach(announcement uuid, student uuid, today date) RETURNS text LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN a.audience_kind = 'SCHOOL' OR EXISTS (
        SELECT 1 FROM announcement_students r WHERE r.announcement_id = a.announcement_id AND NOT EXISTS (
            SELECT 1 FROM student_enrollments x JOIN student_enrollments y USING (class_id)
            WHERE x.student_id = student AND y.student_id = r.student_id
              AND x.active_period * y.active_period && daterange(p.first, school_day(today), '[]')))
        THEN 'SCHOOL' ELSE 'CLASS' END
    FROM announcements a CROSS JOIN LATERAL (SELECT (a.published_at AT TIME ZONE 'Europe/Zurich')::date AS day) d
    CROSS JOIN LATERAL (SELECT coalesce(max(least(upper(period) - 1, d.day)), d.day) AS first FROM released_years WHERE lower(period) <= d.day) p
    WHERE a.announcement_id = announcement
$$;
