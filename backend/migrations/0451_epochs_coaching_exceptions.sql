-- 0451_epochs_coaching_exceptions: the mark *Ausnahme* of a coaching appointment belongs to the student it is about, with its causes (feature
-- epochs; REQ-CUST-ACAD-054; UJ-16.S87; bug #469; DATA-MODEL §4). override_codes are the codes of her warnings; {} beside a reason is an
-- exception from before, whose cause nobody kept. coaching_appointments.override_reason stays for the previous binary, which reads and
-- writes it; it sees the new columns as they were at the change.

ALTER TABLE coaching_appointment_students
    ADD COLUMN override_reason text,
    ADD COLUMN override_codes  text[] NOT NULL DEFAULT '{}',
    ADD CHECK (override_reason IS NOT NULL OR override_codes = '{}');

-- Every student of an appointment that was saved over warnings had the mark. She keeps it, unless none of these holds, judged by what is stored
-- today: the settings of the grid were saved after the appointment, the grid has a maximum per week, or windows that take coaching of which this is
-- none; she has another appointment on that weekday, whatever its time; an offering she ever enrolled in, in any state, lies at that time or was
-- changed after the appointment; the appointment is a single one on a holiday. What left no trace is not seen: a time window whose hours changed
-- since, an enrolment or an appointment deleted since. So a mark can go that had a cause, and one can stay that had none.
UPDATE coaching_appointment_students s SET override_reason = a.override_reason
FROM coaching_appointments a
WHERE a.appointment_id = s.appointment_id AND a.override_reason IS NOT NULL
  AND NOT (
      EXISTS (SELECT 1 FROM coaching_grid_settings g WHERE g.grid_id = a.grid_id AND g.updated_at <= a.updated_at AND g.max_per_week IS NULL
              AND (a.window_id IN (SELECT window_id FROM coaching_windows)
                   OR NOT EXISTS (SELECT 1 FROM coaching_windows cw JOIN time_windows w ON w.time_window_id = cw.window_id WHERE w.grid_id = a.grid_id)))
      AND NOT EXISTS (SELECT 1 FROM coaching_appointment_students o JOIN coaching_appointments oa ON oa.appointment_id = o.appointment_id
                      WHERE o.student_id = s.student_id AND oa.appointment_id <> a.appointment_id AND oa.weekday = a.weekday)
      AND NOT EXISTS (SELECT 1 FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id JOIN module_offerings mo ON mo.offering_id = en.offering_id
                      LEFT JOIN time_windows fw ON fw.grid_id = mo.grid_id AND fw.weekday = mo.weekday AND fw.position = mo.first_window
                      LEFT JOIN time_windows lw ON lw.grid_id = mo.grid_id AND lw.weekday = mo.weekday AND lw.position = mo.last_window
                      LEFT JOIN time_windows aw ON aw.time_window_id = a.window_id
                      WHERE pl.student_id = s.student_id
                        AND (mo.updated_at > a.updated_at
                             OR (mo.weekday = a.weekday AND coalesce(mo.starts_at, fw.starts_at) < coalesce(a.ends_at, aw.ends_at)
                                 AND coalesce(a.starts_at, aw.starts_at) < coalesce(mo.ends_at, lw.ends_at))))
      AND NOT EXISTS (SELECT 1 FROM school_holidays h WHERE a.repeat = 'ONCE' AND a.first_day BETWEEN h.first_day AND h.last_day));
