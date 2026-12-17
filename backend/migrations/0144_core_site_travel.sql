-- 0144_core_site_travel: the travel time between two sites (slice 2E.9, feature epochs reads it; REQ-CUST-ACAD-050; UJ-17.S87, UJ-17.E71,
-- UJ-15.S45, UJ-15.E31, UJ-14.E30). The school sets the minutes per pair of sites (*Fahrzeit*); a pair without a row is 0. A gap on the same day
-- between two offerings at different sites that is shorter than the minutes is the warning CLASH of an enrolment and TEACHER_BUSY of a
-- teacher's offerings: said, never a block (ADR-23). One row per pair, the smaller ID first. Removing a site removes its pairs. The
-- previous binary neither reads nor writes the table.

CREATE TABLE site_travel (
    site_a  uuid    NOT NULL REFERENCES sites (site_id) ON DELETE CASCADE,
    site_b  uuid    NOT NULL REFERENCES sites (site_id) ON DELETE CASCADE,
    minutes integer NOT NULL CHECK (minutes BETWEEN 1 AND 600),
    PRIMARY KEY (site_a, site_b),
    CHECK (site_a < site_b)
);

COMMENT ON TABLE site_travel IS 'retention: NONE (a school setting, no personal data)';

-- The site an offering takes place at: the site of its room, else the site of its time grid, else the first site (as a class or a room
-- without a site belongs to it). NULL while the school has no site.
CREATE FUNCTION offering_site_id(grid uuid, room uuid) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT site_id FROM rooms WHERE room_id = room),
                    (SELECT site_id FROM time_grids WHERE time_grid_id = grid),
                    (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))
$$;

-- The minutes between two sites, 0 for the same site, a pair without a row or an unknown site.
CREATE FUNCTION site_travel_minutes(a uuid, b uuid) RETURNS integer LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT minutes FROM site_travel WHERE site_a = least(a, b) AND site_b = greatest(a, b) AND a <> b), 0)
$$;
