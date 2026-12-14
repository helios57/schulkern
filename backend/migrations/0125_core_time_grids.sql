-- 0125_core_time_grids: the time grids per site and level (slice 2D.10; REQ-CUST-ACAD-038, -008,
-- REQ-CUST-GOV-028; UJ-17.S69, E44, E50, UJ-14.S26, UJ-15.S38, E28; ADR-27, ADR-24). The weekly windows
-- belong to a grid: a name, an optional site and an optional level of the school (NULL = all). One default
-- grid always exists (no site, no level), takes every existing window, offering and self module and is
-- never removed, so a school with one grid works as before. The previous binary neither reads nor
-- writes time_grids; every grid_id defaults to the default grid, so while only the default grid exists
-- its inserts and its reads of all windows stay correct.

CREATE TABLE time_grids (
    time_grid_id uuid PRIMARY KEY DEFAULT uuidv7(),
    name         text    NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60),
    site_id      uuid    REFERENCES sites (site_id),
    level_id     uuid    REFERENCES school_levels (level_id),
    is_default   boolean NOT NULL DEFAULT false,
    CHECK (NOT is_default OR (site_id IS NULL AND level_id IS NULL)),
    CHECK (is_default OR site_id IS NOT NULL OR level_id IS NOT NULL),
    -- One grid per site and level; NULL counts as equal (the default grid is the one of "all" and "all").
    CONSTRAINT time_grids_scope_key UNIQUE NULLS NOT DISTINCT (site_id, level_id)
);
CREATE UNIQUE INDEX time_grids_name_key ON time_grids (lower(name));
CREATE UNIQUE INDEX time_grids_default_key ON time_grids (is_default) WHERE is_default;
CREATE INDEX time_grids_level_idx ON time_grids (level_id);
COMMENT ON TABLE time_grids IS 'retention: NONE (a school setting, no personal data)';

INSERT INTO time_grids (name, is_default) VALUES ('Standardraster', true);

CREATE FUNCTION default_time_grid_id() RETURNS uuid LANGUAGE sql STABLE
AS $$ SELECT time_grid_id FROM time_grids WHERE is_default $$;

ALTER TABLE time_windows ADD COLUMN grid_id uuid NOT NULL DEFAULT default_time_grid_id() REFERENCES time_grids (time_grid_id);
ALTER TABLE time_windows DROP CONSTRAINT time_windows_position_key;
ALTER TABLE time_windows DROP CONSTRAINT time_windows_no_overlap;
ALTER TABLE time_windows
    ADD CONSTRAINT time_windows_position_key UNIQUE (grid_id, weekday, position) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE time_windows
    ADD CONSTRAINT time_windows_no_overlap EXCLUDE USING gist (
        grid_id WITH =,
        weekday WITH =,
        int4range(extract(epoch FROM starts_at)::int, extract(epoch FROM ends_at)::int) WITH &&
    ) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE module_offerings ADD COLUMN grid_id uuid NOT NULL DEFAULT default_time_grid_id() REFERENCES time_grids (time_grid_id);
ALTER TABLE self_modules ADD COLUMN grid_id uuid NOT NULL DEFAULT default_time_grid_id() REFERENCES time_grids (time_grid_id);
CREATE INDEX module_offerings_grid_idx ON module_offerings (grid_id);
CREATE INDEX self_modules_grid_idx ON self_modules (grid_id);

-- The grid of a student on a day (DATA-MODEL §4): the grid of her class's site (a class without a site
-- belongs to the first site) and her level (the school level that holds her grade); the most specific
-- match: site and level, else the site without a level, else all sites with her level, else the default
-- grid. A student without an enrolment on that day has the default grid.
CREATE FUNCTION student_grid_id(p_student uuid, p_day date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce((
        SELECT g.time_grid_id
        FROM (SELECT coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)) AS site_id,
                     (SELECT l.level_id FROM school_levels l WHERE se.grade BETWEEN l.grade_from AND l.grade_to) AS level_id
              FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
              WHERE se.student_id = p_student AND se.active_period @> p_day) s
        JOIN time_grids g ON (g.site_id IS NULL OR g.site_id = s.site_id) AND (g.level_id IS NULL OR g.level_id = s.level_id)
        ORDER BY (g.site_id IS NOT NULL AND g.level_id IS NOT NULL) DESC, (g.site_id IS NOT NULL) DESC, (g.level_id IS NOT NULL) DESC
        LIMIT 1), default_time_grid_id())
$$;

-- Whether a student sees an offering of her grid (slice 2D.10; REQ-CUST-ACAD-042, ADR-27): it is on her
-- grid on the day of the epoch that is nearest to p_today (today when it lies in the epoch), she has a
-- running enrolment in it (not CANCELLED or REJECTED), or it is personal to her. Only the feature epochs
-- calls it; its tables are the feature's, so it belongs to this migration only because it reads student_grid_id.
CREATE FUNCTION student_sees_offering(p_student uuid, p_offering uuid, p_today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
        WHERE o.offering_id = p_offering
          AND (o.personal_for_student_id = p_student
               OR o.grid_id = student_grid_id(p_student, least(greatest(p_today, lower(e.active_period)), upper(e.active_period) - 1))
               OR EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
                          WHERE en.offering_id = o.offering_id AND pl.student_id = p_student
                            AND en.status NOT IN ('CANCELLED', 'REJECTED'))))
$$;
