-- 0513_core_year_choices: what somebody sets by hand for a child in the school year that is prepared (slice 11A.2b; REQ-CUST-ACAD-080,
-- REQ-CUST-ACAD-081, REQ-CUST-ADM-008; ADR-31; docs/architecture/SCHOOL-YEAR.md §3; UJ-07.S6, S20 to S22, S28, E27).

-- Versions are drawn from one sequence, so a choice that is reset and made again never has the version of the one before. It starts above 1, the
-- version of a group in year_class_moves that nobody has touched.
CREATE SEQUENCE year_choice_version START 2;

-- Only what stands by hand; NULL (or class_set, coach_set false) follows the proposal. goes: she is not in the new year; false: she stays although
-- the rule says that she finishes. class_id NULL with class_set: open. coach_user_id NULL with coach_set: no coach of her own, so the class
-- teacher. seen: the fingerprint of what the current year (or her entry) said when the choice was made.
CREATE TABLE year_student_choices (
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    student_id       uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    goes             boolean,
    grade            smallint    CHECK (grade BETWEEN 0 AND 12),
    class_set        boolean     NOT NULL DEFAULT false,
    class_id         uuid        REFERENCES classes (class_id) ON DELETE SET NULL,
    level_id         uuid        REFERENCES school_levels (level_id) ON DELETE SET NULL,
    coach_set        boolean     NOT NULL DEFAULT false,
    coach_user_id    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    seen             bytea       NOT NULL,
    set_by           uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    set_at           timestamptz NOT NULL,
    row_version      bigint      NOT NULL DEFAULT nextval('year_choice_version'),
    PRIMARY KEY (academic_year_id, student_id),
    CHECK (class_set OR class_id IS NULL),
    CHECK (coach_set OR coach_user_id IS NULL)
);
CREATE INDEX year_student_choices_student_idx ON year_student_choices (student_id);
CREATE INDEX year_student_choices_class_idx ON year_student_choices (class_id);
CREATE INDEX year_student_choices_level_idx ON year_student_choices (level_id);
CREATE INDEX year_student_choices_coach_idx ON year_student_choices (coach_user_id);
CREATE INDEX year_student_choices_set_by_idx ON year_student_choices (set_by);
COMMENT ON TABLE year_student_choices IS 'retention: OPERATIONAL (deleted with the release of the year)';

-- Once a year is released, nothing is prepared in it any more. The services say so with a sentence; this holds for whoever forgets to ask. A
-- change that a foreign key makes (a class or an account that goes) is none of a person.
CREATE FUNCTION year_open() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF year_released(NEW.academic_year_id) THEN
        RAISE EXCEPTION 'the school year is released' USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER year_student_choices_open BEFORE INSERT OR UPDATE ON year_student_choices FOR EACH ROW WHEN (pg_trigger_depth() = 0) EXECUTE FUNCTION year_open();
CREATE TRIGGER year_class_moves_open BEFORE INSERT OR UPDATE ON year_class_moves FOR EACH ROW WHEN (pg_trigger_depth() = 0) EXECUTE FUNCTION year_open();

-- year_enrolments of 0511 with what stands by hand on top of the proposal. Each field follows from the ones before it: whether she stays, her
-- grade, her class (where the group of that grade goes), her level, her coach. New columns:
--   state      also GOES: by hand not in the new year
--   by_hand    which fields stand by hand: 1 goes or stays, 2 grade, 4 class, 8 level, 16 coach
--   rule_*     what the proposal says for the field, with the fields before it as they are
--   version    of the choice, 0 without one; seen is its fingerprint now, changed whether it was another one when the choice was made
-- LIMIT 1 and OFFSET 0 are there on purpose: without them the planner copies each step into every step after it (a level was looked up eleven times
-- per child) and takes the one row of the settings for a table of them, and the plan became so large that compiling it took longer than running it.
DROP FUNCTION year_enrolments(uuid, date);
CREATE FUNCTION year_enrolments(p_year uuid, p_day date) RETURNS TABLE (
    student_id uuid, state text, from_class_id uuid, from_grade integer, from_level_id uuid, grade integer, class_id uuid, level_id uuid,
    level_by_hand boolean, own_coach uuid, coach uuid, coach_lost text, first_day date, new_group boolean,
    by_hand integer, rule_goes boolean, rule_grade integer, rule_class_id uuid, rule_level_id uuid, rule_coach uuid, version bigint, seen bytea, changed boolean
) LANGUAGE sql STABLE AS $$
    SELECT e.student_id, 'STAYS', NULL::uuid, NULL::integer, NULL::uuid, e.grade::integer, e.class_id, student_level_id(e.student_id, p_day, p_day),
           student_hand_level_id(e.student_id, p_day, p_day) IS NOT NULL, e.coach_user_id, coalesce(e.coach_user_id, c.class_teacher_user_id), NULL::text,
           lower(e.active_period), false,
           0, false, e.grade::integer, e.class_id, NULL::uuid, coalesce(e.coach_user_id, c.class_teacher_user_id), 0::bigint, NULL::bytea, false
    FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
    WHERE year_released(p_year) AND c.academic_year_id = p_year AND e.active_period @> p_day
    UNION ALL
    SELECT b.student_id, s.state, b.from_class_id, b.from_grade, b.from_level_id, g.grade, k.class_id, l.level_id,
           v.present AND h.level_id IS NULL AND r.kept_level IS NOT NULL, o.own, coalesce(o.own, t.class_teacher_user_id),
           CASE WHEN v.present AND NOT coalesce(h.coach_set, false) THEN w.lost END, b.first_day,
           v.present AND NOT b.enters AND h.grade IS NULL AND (m.from_class_id IS NULL OR m.arose AND m.set_at IS NULL),
           (h.goes IS NOT NULL)::integer + 2 * (h.grade IS NOT NULL)::integer + 4 * coalesce(h.class_set, false)::integer
               + 8 * (h.level_id IS NOT NULL)::integer + 16 * coalesce(h.coach_set, false)::integer,
           b.finishes, b.next_grade, k.rule_class_id, r.level_id, coalesce(CASE WHEN w.lost IS NULL THEN b.had END, t.class_teacher_user_id),
           coalesce(h.row_version, 0), b.seen, h.student_id IS NOT NULL AND h.seen IS DISTINCT FROM b.seen
    FROM academic_years y CROSS JOIN (SELECT last_grade, coach_on_level_change FROM school_settings LIMIT 1) cfg
    CROSS JOIN LATERAL (SELECT year_base_day(y.academic_year_id) AS day LIMIT 1) d
    -- Who may be in the year: the children enrolled at the end of the year before, and those who enter.
    CROSS JOIN LATERAL (
        SELECT e.student_id, false AS enters, e.class_id AS from_class_id, e.grade::integer AS from_grade, student_level_id(e.student_id, d.day, d.day) AS from_level_id,
               o.level_id AS hand_level_id, NULL::uuid AS entry_class_id, e.coach_user_id AS had,
               e.grade >= cfg.last_grade AS finishes, least(e.grade + 1, 12) AS next_grade, lower(y.period) AS first_day,
               sha256(convert_to(concat_ws('|', 'C', e.class_id, e.grade, e.coach_user_id, o.level_id), 'UTF8')) AS seen
        FROM student_enrollments e CROSS JOIN LATERAL (SELECT student_hand_level_id(e.student_id, d.day, d.day) AS level_id OFFSET 0) o WHERE e.active_period @> d.day
        UNION ALL
        SELECT n.student_id, true, NULL, NULL, NULL, NULL, c.class_id, n.coach_user_id, false, n.grade::integer, greatest(n.first_day, lower(y.period)),
               sha256(convert_to(concat_ws('|', 'E', n.first_day, n.grade, n.class_id, n.coach_user_id), 'UTF8'))
        FROM student_entries n LEFT JOIN classes c ON c.class_id = n.class_id AND c.academic_year_id = y.academic_year_id
        WHERE n.first_day < upper(y.period) AND n.first_day > d.day) b
    LEFT JOIN year_student_choices h ON h.academic_year_id = y.academic_year_id AND h.student_id = b.student_id
    CROSS JOIN LATERAL (SELECT CASE WHEN h.goes THEN 'GOES' WHEN b.enters THEN 'ENTERS' WHEN h.goes IS NULL AND b.finishes THEN 'FINISHES' ELSE 'STAYS' END AS state) s
    CROSS JOIN LATERAL (SELECT s.state IN ('STAYS', 'ENTERS') AS present) v
    CROSS JOIN LATERAL (SELECT CASE WHEN v.present THEN coalesce(h.grade::integer, b.next_grade) ELSE coalesce(b.from_grade, b.next_grade) END AS grade) g
    LEFT JOIN year_class_moves m ON m.academic_year_id = y.academic_year_id AND m.from_class_id = b.from_class_id AND m.new_grade = g.grade
    -- A group without a row, for example that of a child who repeats: the rule of now, asked for her alone.
    CROSS JOIN LATERAL (SELECT CASE WHEN v.present AND NOT b.enters AND m.from_class_id IS NULL THEN proposed_class(y.academic_year_id, b.from_class_id, g.grade) END AS class_id OFFSET 0) q
    CROSS JOIN LATERAL (
        SELECT x.rule_class_id, CASE WHEN h.class_set AND v.present THEN h.class_id ELSE x.rule_class_id END AS class_id
        FROM (SELECT CASE WHEN NOT v.present THEN NULL WHEN b.enters THEN b.entry_class_id WHEN m.from_class_id IS NOT NULL THEN m.to_class_id
                          ELSE q.class_id END AS rule_class_id) x) k
    -- A level by hand of the current year goes on while it stands above the level of the new grade: nobody falls back.
    LEFT JOIN school_levels kl ON kl.level_id = b.hand_level_id AND kl.grade_from > g.grade
    LEFT JOIN LATERAL (SELECT z.level_id FROM school_levels z WHERE g.grade BETWEEN z.grade_from AND z.grade_to LIMIT 1) gl ON true
    CROSS JOIN LATERAL (SELECT kl.level_id AS kept_level, CASE WHEN v.present THEN coalesce(kl.level_id, gl.level_id) ELSE b.from_level_id END AS level_id) r
    CROSS JOIN LATERAL (SELECT CASE WHEN v.present THEN coalesce(h.level_id, r.level_id) ELSE r.level_id END AS level_id) l
    CROSS JOIN LATERAL (
        SELECT CASE WHEN b.had IS NULL OR NOT v.present THEN NULL
                    WHEN staff_goes_before(b.had, b.first_day) THEN 'EXIT'
                    WHEN NOT may_coach(b.had) THEN 'ROLE'
                    WHEN NOT b.enters AND l.level_id IS DISTINCT FROM b.from_level_id AND cfg.coach_on_level_change = 'OPEN' THEN 'LEVEL' END AS lost OFFSET 0) w
    CROSS JOIN LATERAL (SELECT CASE WHEN NOT v.present THEN NULL WHEN h.coach_set THEN h.coach_user_id WHEN w.lost IS NULL THEN b.had END AS own) o
    LEFT JOIN classes t ON t.class_id = k.class_id
    WHERE y.academic_year_id = p_year AND NOT year_released(p_year)
$$;

-- Whether somebody enters with a year in preparation, so that the year cannot be removed: yes or no, over all children, also for a reader who finds one of
-- them nowhere because a pickup restriction names her (people.PrepareConn puts views without the child in front of the tables). Nobody learns who or how many.
CREATE FUNCTION year_awaits_somebody(p_year uuid) RETURNS boolean LANGUAGE sql STABLE SET search_path = public, pg_temp AS $$
    SELECT EXISTS (SELECT 1 FROM year_enrolments(p_year, year_base_day(p_year)) WHERE from_class_id IS NULL)
$$;
