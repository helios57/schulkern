-- 0540_comm_conference_rounds: rounds of conferences with parents (feature comm, slice 9B.40; REQ-CUST-COMM-006, -007, -025 to -027; UJ-04.S90 to S94,
-- E90 to E93; DATA-MODEL §3). A conference of a round is a slot and a booking like every other one; new is who comes from the school (the team) and that
-- nobody of it can be in two places.

-- The templates of the school: a round ("1. Elterngespräch") with its settings per level and site, used again every year.
CREATE TABLE conference_plans (
    plan_id     uuid     PRIMARY KEY DEFAULT uuidv7(),
    name        text     NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 80),
    row_version bigint   NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX conference_plans_name_key ON conference_plans (lower(name));
COMMENT ON TABLE conference_plans IS 'retention: NONE (a school setting, no personal data)';

-- The settings of a level at a site; an empty level or site is every one. starts: the beginnings of the slots. for_all: a conference for every family, else
-- only for those who want one, and nobody is assigned a slot. deadline_days counts from the deadline to the day of the round.
CREATE TABLE conference_plan_groups (
    plan_id       uuid     NOT NULL REFERENCES conference_plans (plan_id) ON DELETE CASCADE,
    level_id      uuid     REFERENCES school_levels (level_id) ON DELETE CASCADE,
    site_id       uuid     REFERENCES sites (site_id) ON DELETE CASCADE,
    minutes       smallint NOT NULL CHECK (minutes BETWEEN 5 AND 240),
    starts        time[]   NOT NULL CHECK (cardinality(starts) BETWEEN 1 AND 40),
    for_all       boolean  NOT NULL,
    deadline_days smallint NOT NULL CHECK (deadline_days BETWEEN 1 AND 120),
    remind        boolean  NOT NULL,
    remind_days   smallint NOT NULL CHECK (remind_days BETWEEN 1 AND 60),
    assign        boolean  NOT NULL CHECK (for_all OR NOT assign),
    -- The school's own text of the reminder by language, in the order de-CH, fr-CH, it-CH, en; empty for the text of the program.
    texts         text[]   NOT NULL DEFAULT '{"","","",""}' CHECK (cardinality(texts) = 4),
    UNIQUE NULLS NOT DISTINCT (plan_id, level_id, site_id)
);
COMMENT ON TABLE conference_plan_groups IS 'retention: NONE (a school setting, no personal data)';

CREATE TABLE conference_rounds (
    round_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    name        text        NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 80),
    created_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL,
    opened_at   timestamptz,
    row_version bigint      NOT NULL DEFAULT 1
);
COMMENT ON TABLE conference_rounds IS 'retention: OPERATIONAL';

-- A level at a site in a round, with its own copy of the settings. Its day is that of a date of the school year; once the slots are open it stays.
CREATE TABLE conference_round_groups (
    group_id    uuid     PRIMARY KEY DEFAULT uuidv7(),
    round_id    uuid     NOT NULL REFERENCES conference_rounds (round_id) ON DELETE CASCADE,
    level_id    uuid     REFERENCES school_levels (level_id),
    site_id     uuid     REFERENCES sites (site_id),
    date_id     uuid     REFERENCES school_dates (date_id) ON DELETE SET NULL,
    day         date     NOT NULL,
    deadline    date     NOT NULL CHECK (deadline < day),
    minutes     smallint NOT NULL CHECK (minutes BETWEEN 5 AND 240),
    starts      time[]   NOT NULL CHECK (cardinality(starts) BETWEEN 1 AND 40),
    for_all     boolean  NOT NULL,
    remind      boolean  NOT NULL,
    remind_days smallint NOT NULL CHECK (remind_days BETWEEN 1 AND 60),
    assign      boolean  NOT NULL CHECK (for_all OR NOT assign),
    texts       text[]   NOT NULL DEFAULT '{"","","",""}' CHECK (cardinality(texts) = 4),
    -- The reminder has gone; the deadline has passed, and who had not answered was assigned a slot and everybody told.
    reminded_at timestamptz,
    settled_at  timestamptz,
    -- Checked at the end, so a group can take the place of one that goes.
    UNIQUE NULLS NOT DISTINCT (round_id, level_id, site_id) DEFERRABLE INITIALLY DEFERRED
);
COMMENT ON TABLE conference_round_groups IS 'retention: OPERATIONAL';

-- A child in a round. excluded: she is not invited, with a reason for the team alone. remark: internal, for the team. separate: her parents have a
-- conference each. unplaced_at: the program found no free time for her. unstaffed_at: nobody of her team works at the school any more, and the school admins know.
CREATE TABLE conference_round_students (
    round_id       uuid        NOT NULL REFERENCES conference_rounds (round_id) ON DELETE CASCADE,
    student_id     uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    group_id       uuid        NOT NULL REFERENCES conference_round_groups (group_id) ON DELETE CASCADE,
    excluded       boolean     NOT NULL DEFAULT false,
    exclude_reason text        CHECK (exclude_reason <> '' AND char_length(exclude_reason) <= 500),
    remark         text        CHECK (remark <> '' AND char_length(remark) <= 500),
    separate       boolean     NOT NULL DEFAULT false,
    unplaced_at    timestamptz,
    unstaffed_at   timestamptz,
    row_version    bigint      NOT NULL DEFAULT 1,
    PRIMARY KEY (round_id, student_id)
);
CREATE INDEX conference_round_students_student_idx ON conference_round_students (student_id);
CREATE INDEX conference_round_students_group_idx ON conference_round_students (group_id);
COMMENT ON TABLE conference_round_students IS 'retention: OPERATIONAL';

-- Who of the school talks with the family of a child, the first one first.
CREATE TABLE conference_round_team (
    round_id   uuid     NOT NULL,
    student_id uuid     NOT NULL,
    user_id    uuid     NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    position   smallint NOT NULL,
    PRIMARY KEY (round_id, student_id, user_id),
    FOREIGN KEY (round_id, student_id) REFERENCES conference_round_students (round_id, student_id) ON DELETE CASCADE
);
CREATE INDEX conference_round_team_user_idx ON conference_round_team (user_id);
COMMENT ON TABLE conference_round_team IS 'retention: OPERATIONAL';

-- What somebody of the school narrowed the list of the rounds to, for her next visit.
CREATE TABLE conference_list_views (
    user_id   uuid     PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    round_id  uuid     REFERENCES conference_rounds (round_id) ON DELETE SET NULL,
    by_person boolean  NOT NULL,
    site_id   uuid     REFERENCES sites (site_id) ON DELETE SET NULL,
    level_id  uuid     REFERENCES school_levels (level_id) ON DELETE SET NULL,
    person_id uuid     REFERENCES users (user_id) ON DELETE SET NULL,
    status    smallint NOT NULL
);
COMMENT ON TABLE conference_list_views IS 'retention: OPERATIONAL (a person''s own view setting)';

-- group_id: the slots of one child in a round, which only take up the time of the team once one is booked. round_id without it: a teacher's own slots that
-- count for the round.
ALTER TABLE conference_series
    ADD COLUMN round_id uuid REFERENCES conference_rounds (round_id) ON DELETE CASCADE,
    ADD COLUMN group_id uuid REFERENCES conference_round_groups (group_id) ON DELETE CASCADE,
    ADD CONSTRAINT conference_series_round_check CHECK (group_id IS NULL OR round_id IS NOT NULL);
CREATE INDEX conference_series_round_idx ON conference_series (round_id) WHERE round_id IS NOT NULL;

-- Who else of the school comes to a teacher's own slots.
CREATE TABLE conference_series_team (
    series_id uuid     NOT NULL REFERENCES conference_series (series_id) ON DELETE CASCADE,
    user_id   uuid     NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    position  smallint NOT NULL,
    PRIMARY KEY (series_id, user_id)
);
CREATE INDEX conference_series_team_user_idx ON conference_series_team (user_id);
COMMENT ON TABLE conference_series_team IS 'retention: OPERATIONAL';

-- What a guardian answered instead of a slot: OTHER, another date if possible; NONE, no conference; AGAIN, nothing yet, because the school asked again. until: a last day of
-- her own when the deadline is over.
CREATE TABLE conference_answers (
    series_id   uuid        NOT NULL REFERENCES conference_series (series_id) ON DELETE CASCADE,
    user_id     uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    kind        text        NOT NULL CHECK (kind IN ('OTHER', 'NONE', 'AGAIN')),
    note        text        CHECK (note <> '' AND char_length(note) <= 200),
    until       date,
    answered_at timestamptz NOT NULL,
    PRIMARY KEY (series_id, user_id)
);
COMMENT ON TABLE conference_answers IS 'retention: OPERATIONAL';

-- The program assigned the slot; the family had not answered.
ALTER TABLE conference_bookings ADD COLUMN assigned boolean NOT NULL DEFAULT false;

-- Who of the school is taken when: by a conference (slot_id) or by a time she blocked. One table and one constraint for every way to a conference, so nobody has two at
-- the same time, whoever is faster.
CREATE TABLE conference_busy (
    busy_id uuid      PRIMARY KEY DEFAULT uuidv7(),
    user_id uuid      NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    period  tstzrange NOT NULL CHECK (NOT isempty(period) AND lower(period) IS NOT NULL AND upper(period) IS NOT NULL),
    slot_id uuid      REFERENCES conference_slots (slot_id) ON DELETE CASCADE,
    CONSTRAINT conference_busy_no_overlap EXCLUDE USING gist (user_id WITH =, period WITH &&)
);
CREATE INDEX conference_busy_slot_idx ON conference_busy (slot_id);
COMMENT ON TABLE conference_busy IS 'retention: OPERATIONAL';

-- Who of the school comes to the conferences of a series.
CREATE FUNCTION conference_people(p_series uuid) RETURNS TABLE (user_id uuid, place integer) LANGUAGE sql STABLE AS $$
    SELECT t.user_id, t.position::integer FROM conference_series c JOIN conference_series_students x USING (series_id)
        JOIN conference_round_team t ON t.round_id = c.round_id AND t.student_id = x.student_id
        WHERE c.series_id = p_series AND c.group_id IS NOT NULL
    UNION ALL SELECT c.teacher_user_id, 0 FROM conference_series c WHERE c.series_id = p_series AND c.group_id IS NULL
    UNION ALL SELECT t.user_id, t.position::integer FROM conference_series_team t JOIN conference_series c USING (series_id)
        WHERE c.series_id = p_series AND c.group_id IS NULL AND t.user_id <> c.teacher_user_id
$$;

-- Writes what slots take of the time of their people: an own slot from the moment it is offered, the slot of a round once it is booked.
CREATE FUNCTION conference_occupy(p_slots uuid[]) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM conference_busy WHERE slot_id = ANY(p_slots);
    INSERT INTO conference_busy (user_id, period, slot_id)
        SELECT p.user_id, s.period, s.slot_id
        FROM conference_slots s JOIN conference_series c USING (series_id) CROSS JOIN LATERAL conference_people(c.series_id) p
        WHERE s.slot_id = ANY(p_slots) AND NOT s.removed
          AND (c.group_id IS NULL OR EXISTS (SELECT 1 FROM conference_bookings b WHERE b.slot_id = s.slot_id AND b.status = 'CONFIRMED'))
        ORDER BY p.user_id, s.period;
END $$;

CREATE FUNCTION conference_occupied() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    CASE TG_TABLE_NAME
        WHEN 'conference_slots' THEN PERFORM conference_occupy(ARRAY[NEW.slot_id]);
        WHEN 'conference_bookings' THEN PERFORM conference_occupy(CASE WHEN TG_OP = 'UPDATE' THEN ARRAY[OLD.slot_id, NEW.slot_id] ELSE ARRAY[NEW.slot_id] END);
        WHEN 'conference_series_team' THEN
            PERFORM conference_occupy(ARRAY(SELECT slot_id FROM conference_slots WHERE series_id = NEW.series_id ORDER BY slot_id));
        ELSE
            PERFORM conference_occupy(ARRAY(
                SELECT s.slot_id FROM conference_slots s JOIN conference_series c USING (series_id) JOIN conference_series_students x USING (series_id)
                WHERE c.group_id IS NOT NULL AND c.round_id = r.round_id AND x.student_id = r.student_id AND NOT s.removed
                  AND EXISTS (SELECT 1 FROM conference_bookings b WHERE b.slot_id = s.slot_id AND b.status = 'CONFIRMED') ORDER BY s.slot_id))
            FROM (SELECT CASE WHEN TG_OP = 'DELETE' THEN OLD.round_id ELSE NEW.round_id END AS round_id,
                         CASE WHEN TG_OP = 'DELETE' THEN OLD.student_id ELSE NEW.student_id END AS student_id) r;
    END CASE;
    RETURN NULL;
END $$;

CREATE TRIGGER conference_slots_occupied AFTER INSERT OR UPDATE OF period, removed, teacher_user_id ON conference_slots FOR EACH ROW EXECUTE FUNCTION conference_occupied();
CREATE TRIGGER conference_bookings_occupied AFTER INSERT OR UPDATE OF slot_id, status ON conference_bookings FOR EACH ROW EXECUTE FUNCTION conference_occupied();
CREATE TRIGGER conference_series_team_occupied AFTER INSERT ON conference_series_team FOR EACH ROW EXECUTE FUNCTION conference_occupied();
CREATE TRIGGER conference_round_team_occupied AFTER INSERT OR DELETE ON conference_round_team FOR EACH ROW EXECUTE FUNCTION conference_occupied();

-- The slots there are, and in place of the constraint of one teacher the one of every person.
INSERT INTO conference_busy (user_id, period, slot_id) SELECT teacher_user_id, period, slot_id FROM conference_slots WHERE NOT removed;
ALTER TABLE conference_slots DROP CONSTRAINT conference_slots_no_overlap;
