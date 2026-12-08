-- 0032_time_windows_rooms_subjects: the lists of the school settings of slice 1B.2
-- (REQ-CUST-GOV-024, REQ-CUST-ACAD-006; UJ-17.S24, S50, S51, S62, E10; ADR-27): the sites, the rooms,
-- the subjects with their code prefix and the weekly grid of time windows. They hold no personal data.
-- The previous binary neither reads nor writes these tables; it creates classes without a site, which
-- this binary reads as the school's first site.

-- The sites of the school (*Standorte*). A school without sites or with one shows nothing about sites;
-- from two on, each class and each room belongs to one, and the people and class lists filter by it.
-- The first site (the oldest row, uuidv7 is ordered) is where a class or room without one belongs.
CREATE TABLE sites (
    site_id uuid PRIMARY KEY DEFAULT uuidv7(),
    name    text NOT NULL CHECK (name <> '' AND char_length(name) <= 60)
);
CREATE UNIQUE INDEX sites_name_key ON sites (lower(name));

-- A site in use (a class or a room belongs to it) cannot be removed: no cascade.
ALTER TABLE classes ADD COLUMN site_id uuid REFERENCES sites (site_id);
CREATE INDEX classes_site_idx ON classes (site_id);

-- The rooms (*Räume*): the names offered wherever a room is picked. Offerings (Phase 2) will reference
-- them, so a room in use cannot be deleted; a room may be renamed at any time.
CREATE TABLE rooms (
    room_id uuid PRIMARY KEY DEFAULT uuidv7(),
    name    text NOT NULL CHECK (name <> '' AND char_length(name) <= 60),
    site_id uuid REFERENCES sites (site_id)
);
CREATE UNIQUE INDEX rooms_name_key ON rooms (lower(name));
CREATE INDEX rooms_site_idx ON rooms (site_id);

-- The subjects (*Fächer*) with the three-letter prefix of their module codes (DATA-MODEL, modules):
-- the prefix is fixed once saved, since codes never change.
CREATE TABLE subjects (
    subject_id uuid PRIMARY KEY DEFAULT uuidv7(),
    name       text NOT NULL CHECK (name <> '' AND char_length(name) <= 60),
    prefix     text NOT NULL UNIQUE CHECK (prefix ~ '^[A-Z]{3}$')
);
CREATE UNIQUE INDEX subjects_name_key ON subjects (lower(name));

CREATE FUNCTION subjects_prefix_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.prefix <> OLD.prefix THEN
        RAISE EXCEPTION 'the prefix of a subject never changes' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER subjects_prefix_fixed BEFORE UPDATE OF prefix ON subjects
    FOR EACH ROW EXECUTE FUNCTION subjects_prefix_fixed();

-- The weekly grid (*Zeitfenster*, ADR-27): per weekday (1 Monday … 5 Friday) the windows sorted by
-- their start (position 1, 2, …). A MODULE window takes offerings; a FIXED block (*Coaching*) has a
-- label and takes none. Windows of one day never overlap (they may touch). Both checks are deferred,
-- since a save moves several windows at once.
CREATE TABLE time_windows (
    time_window_id uuid PRIMARY KEY DEFAULT uuidv7(),
    weekday        smallint NOT NULL CHECK (weekday BETWEEN 1 AND 5),
    position       smallint NOT NULL CHECK (position BETWEEN 1 AND 20),
    starts_at      time     NOT NULL,
    ends_at        time     NOT NULL CHECK (ends_at > starts_at),
    kind           text     NOT NULL CHECK (kind IN ('MODULE', 'FIXED')),
    label          text     CHECK (kind = 'MODULE' AND label IS NULL
                                   OR kind = 'FIXED' AND label <> '' AND char_length(label) <= 40),
    CONSTRAINT time_windows_position_key UNIQUE (weekday, position) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT time_windows_no_overlap EXCLUDE USING gist (
        weekday WITH =,
        int4range(extract(epoch FROM starts_at)::int, extract(epoch FROM ends_at)::int) WITH &&
    ) DEFERRABLE INITIALLY DEFERRED
);

COMMENT ON TABLE sites IS 'retention: NONE (no personal data)';
COMMENT ON TABLE rooms IS 'retention: NONE (no personal data)';
COMMENT ON TABLE subjects IS 'retention: NONE (no personal data)';
COMMENT ON TABLE time_windows IS 'retention: NONE (no personal data)';
