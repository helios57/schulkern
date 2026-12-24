-- 0415_core_visits: visitors who are announced for a day (*Besuche*; REQ-CUST-GOV-056, slice 7B.8; UJ-09.S87, S88, S95, E85).

-- What a visit is about, as the school names it. A removed kind stays on the visits that have it.
CREATE TABLE visit_kinds (
    kind_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    name       text        NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 40),
    position   smallint    NOT NULL,
    removed_at timestamptz
);
CREATE UNIQUE INDEX visit_kinds_name_idx ON visit_kinds (lower(name)) WHERE removed_at IS NULL;
COMMENT ON TABLE visit_kinds IS 'retention: NONE (a school setting, no personal data)';
INSERT INTO visit_kinds (name, position) VALUES ('Schnuppern', 1), ('Handwerk', 2), ('Elternbesuch', 3);

-- One row: when the team is reminded on the last school day before a visit; row_version counts the saves of the card.
CREATE TABLE visit_settings (
    id          boolean PRIMARY KEY DEFAULT true CHECK (id),
    remind_at   time    NOT NULL DEFAULT '15:00',
    row_version bigint  NOT NULL DEFAULT 1
);
COMMENT ON TABLE visit_settings IS 'retention: NONE (a school setting, no personal data)';
INSERT INTO visit_settings DEFAULT VALUES;

-- parts: the morning, the midday and the afternoon (bits 0 to 2, settings.Part). No level: the whole site; no site: the school has none, or its first
-- one. A cancelled visit stands on no list; the row goes with the others after its day, so the notice can say until then who does not come.
CREATE TABLE visits (
    visit_id     uuid        PRIMARY KEY DEFAULT uuidv7(),
    day          date        NOT NULL,
    site_id      uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    level_id     uuid        REFERENCES school_levels (level_id) ON DELETE SET NULL,
    parts        bit(3)      NOT NULL CHECK (parts <> B'000'),
    first_name   text        NOT NULL CHECK (btrim(first_name) <> '' AND char_length(first_name) <= 60),
    last_name    text        NOT NULL CHECK (btrim(last_name) <> '' AND char_length(last_name) <= 60),
    kind_id      uuid        REFERENCES visit_kinds (kind_id),
    remark       text        CHECK (btrim(remark) <> '' AND char_length(remark) <= 80),
    eats         boolean     NOT NULL,
    entered_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    reminded_at  timestamptz,
    cancelled_at timestamptz,
    row_version  bigint      NOT NULL DEFAULT 1,
    updated_at   timestamptz NOT NULL,
    CHECK (kind_id IS NULL OR remark IS NULL)
);
CREATE INDEX visits_day_idx ON visits (day);
CREATE INDEX visits_site_idx ON visits (site_id);
CREATE INDEX visits_level_idx ON visits (level_id);
CREATE INDEX visits_kind_idx ON visits (kind_id);
CREATE INDEX visits_entered_idx ON visits (entered_by);
COMMENT ON TABLE visits IS 'retention: VISIT (deleted in the night after the day)';

-- Who was told of a visit: the same people hear when it changes or is cancelled.
CREATE TABLE visit_told (
    visit_id uuid NOT NULL REFERENCES visits (visit_id) ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (visit_id, user_id)
);
CREATE INDEX visit_told_user_idx ON visit_told (user_id);
COMMENT ON TABLE visit_told IS 'retention: VISIT (with its visit)';
