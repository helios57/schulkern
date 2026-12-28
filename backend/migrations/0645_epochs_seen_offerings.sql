-- 0645_epochs_seen_offerings: all offerings a student sees in some epochs, in one question (issue #563; REQ-CUST-ACAD-042, -043;
-- UJ-17.S79). student_sees_offering (0512) asks for one offering, and a list that called it for each row worked out the grid of the student
-- again and again: 200 ms for an epoch of 1200 offerings. This one works out her grids and her enrolments once: 2 ms. The two say the same
-- (TestSeenOfferings compares them for every student, epoch and offering); whoever asks for one offering keeps asking the other.

CREATE FUNCTION student_seen_offerings(p_student uuid, p_epochs uuid[], p_today date) RETURNS SETOF uuid LANGUAGE sql STABLE AS $$
    WITH spans AS MATERIALIZED (
        SELECT e.epoch_id, e.academic_year_id, least(greatest(p_today, lower(e.active_period)), upper(e.active_period) - 1) AS day, lower(e.active_period) AS since
        FROM epochs e WHERE e.epoch_id = ANY(p_epochs) AND year_released(e.academic_year_id)),
    grids AS MATERIALIZED (
        SELECT s.epoch_id, g.time_grid_id FROM spans s CROSS JOIN time_grids g
        WHERE student_sees_grid(p_student, g.time_grid_id, s.academic_year_id, s.day, s.since)),
    hers AS MATERIALIZED (
        SELECT en.offering_id FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id
        WHERE pl.student_id = p_student AND en.status NOT IN ('CANCELLED', 'REJECTED'))
    SELECT o.offering_id FROM spans s JOIN module_offerings o ON o.epoch_id = s.epoch_id
    WHERE o.personal_for_student_id = p_student
       OR (o.epoch_id, o.grid_id) IN (SELECT g.epoch_id, g.time_grid_id FROM grids g)
       OR o.offering_id IN (SELECT h.offering_id FROM hers h)
$$;
