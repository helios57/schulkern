-- 0151_epochs_sees_offering: the visibility function of the feature epochs belongs to a migration of epochs (owner,
-- 2026-12-18; ADR-24; issue #105). student_sees_offering reads module_offerings, epochs, enrolments, epoch_plans and
-- the grid unlocks and rules, all tables of the feature, but 0125 (core) created it and 0127 and 0133 replaced it.
-- Those migrations are rolled out and stay as they are; this one holds the definition that counts from now on, the
-- same body as 0133 (nothing changes for the previous binary or for any caller). Core code never calls it.
CREATE OR REPLACE FUNCTION student_sees_offering(p_student uuid, p_offering uuid, p_today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
        WHERE o.offering_id = p_offering
          AND (o.personal_for_student_id = p_student
               OR student_sees_grid(p_student, o.grid_id, e.academic_year_id,
                                    least(greatest(p_today, lower(e.active_period)), upper(e.active_period) - 1))
               OR EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
                          WHERE en.offering_id = o.offering_id AND pl.student_id = p_student
                            AND en.status NOT IN ('CANCELLED', 'REJECTED'))))
$$;
