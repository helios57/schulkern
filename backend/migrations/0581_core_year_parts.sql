-- 0581_core_year_parts: parts of the next school year that the team reads before the year is released (REQ-CUST-GOV-079, -080; UJ-07.S37 to S40, E38, E39).

-- A part is there for its audience while the row stands and the year is in preparation. Who that is, is asked at every read (core yearparts.Readers) and
-- stored nowhere. round counts the notices of changes: a confirmation holds for the round it was given in.
CREATE TABLE year_parts (
    academic_year_id uuid    NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    part             text    NOT NULL CHECK (part IN ('DATES', 'COACHES', 'CLASSES', 'EPOCHS')),
    audience         text    NOT NULL CHECK (audience IN ('TEAM', 'PLACES', 'PERSONS')),
    deadline         date,
    reminded         boolean NOT NULL DEFAULT false,
    round            integer NOT NULL DEFAULT 1,
    row_version      bigint  NOT NULL DEFAULT 1,
    PRIMARY KEY (academic_year_id, part)
);
COMMENT ON TABLE year_parts IS 'retention: NONE (no personal data)';

-- The sites and levels of the audience PLACES. When the last one is removed from the school, nobody is left, never everybody.
CREATE TABLE year_part_places (
    academic_year_id uuid NOT NULL,
    part             text NOT NULL,
    site_id          uuid REFERENCES sites (site_id) ON DELETE CASCADE,
    level_id         uuid REFERENCES school_levels (level_id) ON DELETE CASCADE,
    FOREIGN KEY (academic_year_id, part) REFERENCES year_parts (academic_year_id, part) ON DELETE CASCADE,
    CHECK (site_id IS NOT NULL OR level_id IS NOT NULL),
    UNIQUE NULLS NOT DISTINCT (academic_year_id, part, site_id, level_id)
);
COMMENT ON TABLE year_part_places IS 'retention: NONE (no personal data)';

CREATE TABLE year_part_people (
    academic_year_id uuid NOT NULL,
    part             text NOT NULL,
    user_id          uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (academic_year_id, part, user_id),
    FOREIGN KEY (academic_year_id, part) REFERENCES year_parts (academic_year_id, part) ON DELETE CASCADE
);
COMMENT ON TABLE year_part_people IS 'retention: OPERATIONAL';

-- Each entry of a part as the team was told of it last: what is another one now is a change it has not been told of. state is a message of the part (DATES:
-- schulkern.core.v1.SchoolDate); round is the one in which the entry was told of. team is who was entered at a date that is gone since.
CREATE TABLE year_part_told (
    academic_year_id uuid    NOT NULL,
    part             text    NOT NULL,
    entry_id         uuid    NOT NULL,
    state            bytea   NOT NULL,
    round            integer NOT NULL,
    team             uuid[]  NOT NULL DEFAULT '{}',
    PRIMARY KEY (academic_year_id, part, entry_id),
    FOREIGN KEY (academic_year_id, part) REFERENCES year_parts (academic_year_id, part) ON DELETE CASCADE
);
CREATE INDEX year_part_told_entry_idx ON year_part_told (entry_id);
COMMENT ON TABLE year_part_told IS 'retention: OPERATIONAL (goes with the part)';

CREATE TABLE year_part_confirmations (
    academic_year_id uuid    NOT NULL,
    part             text    NOT NULL,
    user_id          uuid    NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    round            integer NOT NULL,
    PRIMARY KEY (academic_year_id, part, user_id),
    FOREIGN KEY (academic_year_id, part) REFERENCES year_parts (academic_year_id, part) ON DELETE CASCADE
);
COMMENT ON TABLE year_part_confirmations IS 'retention: OPERATIONAL';

-- What the team writes back, for the school admins alone. entry_id names an entry of the part, NULL the whole of it; about is that entry in words, which stay
-- when it is gone.
CREATE TABLE year_part_feedback (
    feedback_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    academic_year_id uuid        NOT NULL,
    part             text        NOT NULL,
    user_id          uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    entry_id         uuid,
    about            text        NOT NULL DEFAULT '',
    text             text        NOT NULL CHECK (btrim(text) <> '' AND char_length(text) <= 1000),
    written_at       timestamptz NOT NULL,
    settled          boolean     NOT NULL DEFAULT false,
    FOREIGN KEY (academic_year_id, part) REFERENCES year_parts (academic_year_id, part) ON DELETE CASCADE
);
CREATE INDEX year_part_feedback_part_idx ON year_part_feedback (academic_year_id, part);
COMMENT ON TABLE year_part_feedback IS 'retention: OPERATIONAL';

-- Whoever was entered at a date that goes: the collected notice tells her too. A draft of a day off that becomes a holiday keeps its ID and its team.
CREATE FUNCTION school_date_gone() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    gone uuid := (to_jsonb(OLD) ->> TG_ARGV[0])::uuid;
BEGIN
    IF EXISTS (SELECT 1 FROM school_dates WHERE date_id = gone) OR EXISTS (SELECT 1 FROM school_holidays WHERE holiday_id = gone) THEN
        RETURN NULL;
    END IF;
    UPDATE year_part_told SET team = ARRAY(SELECT user_id FROM school_date_team WHERE date_id = gone) WHERE entry_id = gone;
    DELETE FROM school_date_team WHERE date_id = gone;
    RETURN NULL;
END
$$;
CREATE TRIGGER school_dates_gone AFTER DELETE ON school_dates FOR EACH ROW EXECUTE FUNCTION school_date_gone('date_id');
CREATE TRIGGER school_holidays_gone AFTER DELETE ON school_holidays FOR EACH ROW EXECUTE FUNCTION school_date_gone('holiday_id');
