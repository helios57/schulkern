-- 0163_epochs_level_in_epoch: the level and the grid of a student in an epoch (issue #361; REQ-CUST-GOV-028,
-- REQ-CUST-ACAD-038, -040, -048, -051; UJ-17.S101; ADR-24, ADR-27). A level set by hand from a day on counts for the
-- epochs that begin on that day or later: an epoch that had begun keeps the level it began with. The functions belong to
-- the feature epochs, because they read its table; the level itself is core's (0162).

-- The level of a student in an epoch: on the day of the epoch nearest to p_today, as it was when the epoch began.
-- NULL when she has none (no level holds her grade) or is not enrolled on that day.
CREATE FUNCTION student_level_in_epoch(p_student uuid, p_epoch uuid, p_today date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT student_level_id(p_student, least(greatest(p_today, lower(e.active_period)), upper(e.active_period) - 1), lower(e.active_period))
    FROM epochs e WHERE e.epoch_id = p_epoch
$$;

-- The grid of a student in an epoch, on the same day and with the same level.
CREATE FUNCTION student_grid_in_epoch(p_student uuid, p_epoch uuid, p_today date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT student_grid_id(p_student, least(greatest(p_today, lower(e.active_period)), upper(e.active_period) - 1), lower(e.active_period))
    FROM epochs e WHERE e.epoch_id = p_epoch
$$;

-- The first day of the epoch that holds a day (of two that overlap, the later one); the day itself outside every epoch.
CREATE FUNCTION epoch_begins(p_day date) RETURNS date LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT max(lower(e.active_period)) FROM epochs e WHERE e.active_period @> p_day), p_day)
$$;

-- The grid a student's week draws on a day: the one of the epoch that holds it.
CREATE FUNCTION student_week_grid_id(p_student uuid, p_day date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT student_grid_id(p_student, p_day, epoch_begins(p_day))
$$;

-- Whether a student sees the offerings of a grid in a school year on a day (0133), in an epoch that began on p_since.
CREATE FUNCTION student_sees_grid(p_student uuid, p_grid uuid, p_year uuid, p_day date, p_since date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT p_grid = student_grid_id(p_student, p_day, p_since)
        OR student_grid_unlocked(p_student, p_grid, p_year, p_day)
        OR student_grid_by_rule(p_student, p_grid, p_day)
$$;

-- Whether a student sees an offering (DATA-MODEL §4): as in 0151, with her level in the offering's epoch.
CREATE OR REPLACE FUNCTION student_sees_offering(p_student uuid, p_offering uuid, p_today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
        WHERE o.offering_id = p_offering
          AND (o.personal_for_student_id = p_student
               OR student_sees_grid(p_student, o.grid_id, e.academic_year_id,
                                    least(greatest(p_today, lower(e.active_period)), upper(e.active_period) - 1), lower(e.active_period))
               OR EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
                          WHERE en.offering_id = o.offering_id AND pl.student_id = p_student
                            AND en.status NOT IN ('CANCELLED', 'REJECTED'))))
$$;
