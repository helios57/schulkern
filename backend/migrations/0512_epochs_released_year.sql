-- 0512_epochs_released_year: an offering of a school year in preparation is no offering for a student (slice 11A.2a; REQ-CUST-GOV-062,
-- REQ-CUST-ACAD-084; ADR-31; UJ-07.E20). The function belongs to epochs (0151); this one holds the definition that counts from now on: that of
-- 0163, for the years that are released.
CREATE OR REPLACE FUNCTION student_sees_offering(p_student uuid, p_offering uuid, p_today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
        WHERE o.offering_id = p_offering AND year_released(e.academic_year_id)
          AND (o.personal_for_student_id = p_student
               OR student_sees_grid(p_student, o.grid_id, e.academic_year_id,
                                    least(greatest(p_today, lower(e.active_period)), upper(e.active_period) - 1), lower(e.active_period))
               OR EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
                          WHERE en.offering_id = o.offering_id AND pl.student_id = p_student
                            AND en.status NOT IN ('CANCELLED', 'REJECTED'))))
$$;
