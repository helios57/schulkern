-- 0398_core_school_dates: the dates of the school year (REQ-CUST-COMM-020 to -022; UJ-17.S142 to S148, E142 to E144).

-- The kinds of dates are the school's own list. day_off: a date of this kind is a holiday or a day off. Those stand in school_holidays alone, which the
-- meals, the duty, the coaching and the calendars read, so there is one source. A kind that dates still have is retired instead of removed.
CREATE TABLE date_kinds (
    kind_id     uuid     PRIMARY KEY DEFAULT uuidv7(),
    name        text     NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60),
    description text     NOT NULL DEFAULT '' CHECK (char_length(description) <= 300),
    day_off     boolean  NOT NULL DEFAULT false,
    position    smallint NOT NULL DEFAULT 1000,
    retired     boolean  NOT NULL DEFAULT false,
    row_version bigint   NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX date_kinds_name_key ON date_kinds (lower(name)) WHERE NOT retired;
COMMENT ON TABLE date_kinds IS 'retention: NONE (a school setting, no personal data)';

INSERT INTO date_kinds (position, name, description, day_off) VALUES
    (1, 'Schulanfang', 'Der erste Tag, zum Beispiel mit der Begrüssung der neuen Kinder.', false),
    (2, 'Elternabend', 'Abend für die Eltern, mit oder ohne Thema.', false),
    (3, 'Elterngespräche', 'Ein Tag mit Gesprächen; für jeden Tag ein eigener Termin.', false),
    (4, 'Weiterbildung für Eltern', 'Vortrag oder Kurs für die Eltern.', false),
    (5, 'Aufführung', 'Theater, Konzert oder Ausstellung der Kinder.', false),
    (6, 'Abschlussfest', 'Das Fest am Ende des Schuljahres.', false),
    (7, 'Landschulwoche/Lager', 'Mehrere Tage auswärts.', false),
    (8, 'Ferien', 'Mehrere Tage ohne Schule für alle.', true),
    (9, 'schulfreier Tag', 'Einzelne Tage ohne Schule für alle.', true),
    (10, 'Spezialdatum', 'Alles, was sonst noch wichtig ist.', false);

-- A date of a school year: one day or several, both inclusive. A draft is read by the office alone. team_only: the families do not see it. Without a row in
-- school_date_places it holds for the whole school.
CREATE TABLE school_dates (
    date_id          uuid     PRIMARY KEY DEFAULT uuidv7(),
    academic_year_id uuid     NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    kind_id          uuid     NOT NULL REFERENCES date_kinds (kind_id),
    title            text     NOT NULL CHECK (btrim(title) <> '' AND char_length(title) <= 100),
    first_day        date     NOT NULL,
    last_day         date     NOT NULL CHECK (last_day >= first_day),
    starts_at        time,
    ends_at          time,
    place            text     NOT NULL DEFAULT '' CHECK (char_length(place) <= 100),
    note             text     NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
    team_only        boolean  NOT NULL DEFAULT false,
    draft            boolean  NOT NULL DEFAULT false,
    -- The date of the year before it was copied from: copying the year again leaves out what has a copy.
    copied_from      uuid     REFERENCES school_dates (date_id) ON DELETE SET NULL,
    row_version      bigint   NOT NULL DEFAULT 1,
    CHECK (ends_at IS NULL OR starts_at IS NOT NULL),
    CHECK (ends_at IS NULL OR last_day > first_day OR ends_at > starts_at)
);
CREATE INDEX school_dates_year_idx ON school_dates (academic_year_id, first_day);
CREATE INDEX school_dates_kind_idx ON school_dates (kind_id);
CREATE UNIQUE INDEX school_dates_copied_key ON school_dates (copied_from);
COMMENT ON TABLE school_dates IS 'retention: NONE (no personal data)';

-- Where a date holds: a site, a level, or a level at a site. A site or level that a date names is in use and cannot be removed; a date of a school year that
-- is over does not hold it back and keeps its name alone (gone).
CREATE TABLE school_date_places (
    date_id  uuid NOT NULL REFERENCES school_dates (date_id) ON DELETE CASCADE,
    site_id  uuid REFERENCES sites (site_id),
    level_id uuid REFERENCES school_levels (level_id),
    gone     text,
    CHECK (CASE WHEN gone IS NULL THEN site_id IS NOT NULL OR level_id IS NOT NULL ELSE site_id IS NULL AND level_id IS NULL END)
);
CREATE UNIQUE INDEX school_date_places_key ON school_date_places (date_id, site_id, level_id) NULLS NOT DISTINCT WHERE gone IS NULL;
CREATE INDEX school_date_places_gone_idx ON school_date_places (date_id) WHERE gone IS NOT NULL;
COMMENT ON TABLE school_date_places IS 'retention: NONE (no personal data)';

-- Where a member of the staff works; without a row she sees every date. The settings keep a site or a level that somebody of today's staff works at; her exit
-- removes her rows, and the cascade those of an account without a role of the staff.
CREATE TABLE staff_places (
    user_id  uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    site_id  uuid REFERENCES sites (site_id) ON DELETE CASCADE,
    level_id uuid REFERENCES school_levels (level_id) ON DELETE CASCADE,
    CHECK (site_id IS NOT NULL OR level_id IS NOT NULL),
    UNIQUE NULLS NOT DISTINCT (user_id, site_id, level_id)
);
COMMENT ON TABLE staff_places IS 'retention: OPERATIONAL';

-- A holiday or day off can have a kind the school admin chose and a note. The previous binary writes neither; without a kind a holiday has the one of day_off_kind.
ALTER TABLE school_holidays
    ADD COLUMN kind_id     uuid   REFERENCES date_kinds (kind_id),
    ADD COLUMN note        text   NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
    ADD COLUMN row_version bigint NOT NULL DEFAULT 1;

-- The kind of a holiday nobody chose one for: of the kinds of days off the first in the list for a span of more than four days, the last for a shorter one.
CREATE FUNCTION day_off_kind(p_first date, p_last date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT kind_id FROM date_kinds WHERE day_off AND NOT retired
    ORDER BY CASE WHEN p_last - p_first >= 4 THEN position ELSE -position END, kind_id LIMIT 1
$$;

-- When the family of a child received the letter with the dates of a school year. The list shows families: the children who share a guardian.
CREATE TABLE date_letters (
    student_id       uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    academic_year_id uuid NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    received_on      date NOT NULL,
    PRIMARY KEY (student_id, academic_year_id)
);
COMMENT ON TABLE date_letters IS 'retention: OPERATIONAL';
