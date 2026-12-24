-- 0413_core_staff_plan: at which site and in which parts of the day the adults are (REQ-CUST-GOV-055, slice 7B.2; UJ-09.S80, S81, S94, E80, E89).

-- Who can be planned: a member of the staff by her account, or somebody without a login (an intern) by name, site and last day; never both, so
-- nobody makes up an account for her. row_version counts the saves of her plans: a form that was opened before another save is refused.
CREATE TABLE staff_members (
    member_id   uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id     uuid        UNIQUE REFERENCES users (user_id) ON DELETE CASCADE,
    first_name  text        CHECK (btrim(first_name) <> '' AND char_length(first_name) <= 60),
    last_name   text        CHECK (btrim(last_name) <> '' AND char_length(last_name) <= 60),
    site_id     uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    last_day    date,
    row_version bigint      NOT NULL DEFAULT 0,
    updated_at  timestamptz NOT NULL,
    CONSTRAINT staff_members_one_kind CHECK (
        CASE WHEN user_id IS NOT NULL THEN num_nonnulls(first_name, last_name, site_id, last_day) = 0
             ELSE num_nonnulls(first_name, last_name, last_day) = 3 END)
);
CREATE INDEX staff_members_site_idx ON staff_members (site_id);
COMMENT ON TABLE staff_members IS 'retention: OPERATIONAL (somebody without a login goes one school year after her last day, a member of the staff with her account)';

-- A week that holds from a day until the next row of the person; one without parts ends the week before it.
CREATE TABLE staff_plans (
    member_id  uuid NOT NULL REFERENCES staff_members (member_id) ON DELETE CASCADE,
    valid_from date NOT NULL,
    PRIMARY KEY (member_id, valid_from)
);
COMMENT ON TABLE staff_plans IS 'retention: OPERATIONAL (weeks that ended before the last school year)';

-- part: 1 the morning, 2 the midday, 3 the afternoon (settings.Part). No site: the school has none, or its first one; no level: the whole site.
CREATE TABLE staff_plan_parts (
    member_id  uuid     NOT NULL,
    valid_from date     NOT NULL,
    weekday    smallint NOT NULL CHECK (weekday BETWEEN 1 AND 5),
    part       smallint NOT NULL CHECK (part BETWEEN 1 AND 3),
    site_id    uuid     REFERENCES sites (site_id) ON DELETE SET NULL,
    level_id   uuid     REFERENCES school_levels (level_id) ON DELETE SET NULL,
    PRIMARY KEY (member_id, valid_from, weekday, part),
    FOREIGN KEY (member_id, valid_from) REFERENCES staff_plans (member_id, valid_from) ON DELETE CASCADE
);
CREATE INDEX staff_plan_parts_site_idx ON staff_plan_parts (site_id);
CREATE INDEX staff_plan_parts_level_idx ON staff_plan_parts (level_id);
COMMENT ON TABLE staff_plan_parts IS 'retention: OPERATIONAL (with its staff_plans row)';

-- One part of one day that differs from the week: somewhere else, or not there. A substitute has only such rows.
CREATE TABLE staff_days (
    member_id uuid     NOT NULL REFERENCES staff_members (member_id) ON DELETE CASCADE,
    day       date     NOT NULL,
    part      smallint NOT NULL CHECK (part BETWEEN 1 AND 3),
    there     boolean  NOT NULL,
    site_id   uuid     REFERENCES sites (site_id) ON DELETE SET NULL,
    level_id  uuid     REFERENCES school_levels (level_id) ON DELETE SET NULL,
    PRIMARY KEY (member_id, day, part),
    CHECK (there OR (site_id IS NULL AND level_id IS NULL))
);
CREATE INDEX staff_days_day_idx ON staff_days (day);
CREATE INDEX staff_days_site_idx ON staff_days (site_id);
CREATE INDEX staff_days_level_idx ON staff_days (level_id);
COMMENT ON TABLE staff_days IS 'retention: OPERATIONAL (days before the last school year)';

-- Away from a first to a last day, whole days or parts of them. It goes before the week and the single days, and there is no reason on purpose.
CREATE TABLE staff_absences (
    absence_id  uuid        PRIMARY KEY DEFAULT uuidv7(),
    member_id   uuid        NOT NULL REFERENCES staff_members (member_id) ON DELETE CASCADE,
    first_day   date        NOT NULL,
    last_day    date        NOT NULL CHECK (last_day >= first_day AND last_day - first_day <= 400),
    parts       bit(3)      NOT NULL CHECK (parts <> B'000'),
    row_version bigint      NOT NULL DEFAULT 1,
    updated_at  timestamptz NOT NULL
);
CREATE INDEX staff_absences_member_idx ON staff_absences (member_id, last_day);
COMMENT ON TABLE staff_absences IS 'retention: OPERATIONAL (absences that ended before the last school year)';
