-- 0400_bus_routes: the lines, stops and riders of the school bus (feature bus, slice 6C.0; REQ-CUST-OPS-006; UJ-03.S70, S71, E70, E71;
-- DATA-MODEL §3). A line runs out in the morning and home again, each on weekdays of its own; a school whose bus drives at noon on
-- Wednesday keeps a second line. The previous binary neither reads nor writes these tables.

-- The line itself: what holds on every day. seats is the soft limit of a trip, NULL for none; without a site the line serves every site.
CREATE TABLE bus_routes (
    route_id       uuid     PRIMARY KEY DEFAULT uuidv7(),
    name           text     NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60),
    seats          smallint CHECK (seats BETWEEN 1 AND 200),
    driver_user_id uuid     REFERENCES users (user_id) ON DELETE SET NULL,
    site_id        uuid     REFERENCES sites (site_id) ON DELETE SET NULL,
    row_version    bigint   NOT NULL DEFAULT 1
);
COMMENT ON TABLE bus_routes IS 'retention: OPERATIONAL (a line and who drives it)';

-- A stop is the identity that a ride names. Its name and its time on a day stand in the timetables; name is the last one that was entered, for a
-- stop that no timetable holds any more.
CREATE TABLE bus_stops (
    stop_id  uuid PRIMARY KEY DEFAULT uuidv7(),
    route_id uuid NOT NULL REFERENCES bus_routes (route_id) ON DELETE CASCADE,
    name     text NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60)
);
CREATE INDEX bus_stops_route ON bus_stops (route_id);
COMMENT ON TABLE bus_stops IS 'retention: NONE (no personal data)';

-- The timetable of one direction of a line on a stretch of days. A change of a line closes the timetable that holds and starts another
-- one, so a past day always shows what was valid then, and a coming one can be prepared. The directions are apart because a change made
-- after the morning trip has left holds today for the way home and only tomorrow for the way out. A direction that does not run has none;
-- a line is in use as long as one of its timetables holds today or later. weekdays: bit 0 Monday to bit 4 Friday; school_time is when the
-- way out ends at the school, or when the way home begins there.
CREATE TABLE bus_timetables (
    timetable_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    route_id     uuid        NOT NULL REFERENCES bus_routes (route_id) ON DELETE CASCADE,
    direction    text        NOT NULL CHECK (direction IN ('OUT', 'HOME')),
    valid_period daterange   NOT NULL CHECK (NOT isempty(valid_period)),
    weekdays     smallint    NOT NULL CHECK (weekdays BETWEEN 1 AND 31),
    school_time  time        NOT NULL,
    created_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL,
    EXCLUDE USING gist (route_id WITH =, direction WITH =, valid_period WITH &&)
);
COMMENT ON TABLE bus_timetables IS 'retention: OPERATIONAL (when a line runs, and who entered it)';

CREATE TABLE bus_timetable_stops (
    timetable_id uuid     NOT NULL REFERENCES bus_timetables (timetable_id) ON DELETE CASCADE,
    stop_id      uuid     NOT NULL REFERENCES bus_stops (stop_id) ON DELETE CASCADE,
    position     smallint NOT NULL,
    name         text     NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60),
    stops_at     time     NOT NULL,
    PRIMARY KEY (timetable_id, stop_id)
);
CREATE INDEX bus_timetable_stops_stop ON bus_timetable_stops (stop_id);
COMMENT ON TABLE bus_timetable_stops IS 'retention: NONE (no personal data)';

-- What the family and the office agreed: where a child boards or gets off, per weekday and direction, so each household can have its own
-- stop. Another agreement ends the rows and starts new ones, so a past day keeps its ride; without an end one goes on to the end of the
-- school year in which it begins. A timetable never changes an agreement: whether a trip makes the ride on a day, and when, follows from the
-- timetable of that day (bus_rides, 0407).
CREATE TABLE bus_subscriptions (
    subscription_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id      uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    weekday         smallint    NOT NULL CHECK (weekday BETWEEN 1 AND 5),
    direction       text        NOT NULL CHECK (direction IN ('OUT', 'HOME')),
    stop_id         uuid        NOT NULL REFERENCES bus_stops (stop_id),
    valid_period    daterange   NOT NULL CHECK (NOT isempty(valid_period)),
    created_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL,
    override_reason text        CHECK (override_reason <> '' AND char_length(override_reason) <= 500),
    override_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    override_at     timestamptz,
    EXCLUDE USING gist (student_id WITH =, weekday WITH =, direction WITH =, valid_period WITH &&)
);
CREATE INDEX bus_subscriptions_stop ON bus_subscriptions (stop_id);
COMMENT ON TABLE bus_subscriptions IS 'retention: OPERATIONAL (where a child boards the bus and gets off)';

-- One row per child whose rides were ever entered: the row a change locks, and the version its form was opened with. last_entry is the latest
-- first day of a week that the office has entered for her, also of one without a ride: whoever rode to the end of the last school year and has no
-- entry behind it is named to the office.
CREATE TABLE bus_riders (
    student_id  uuid   PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    row_version bigint NOT NULL,
    last_entry  date
);
COMMENT ON TABLE bus_riders IS 'retention: OPERATIONAL (the version of a child''s rides)';
