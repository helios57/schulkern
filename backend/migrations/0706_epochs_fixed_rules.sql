-- 0706_epochs_fixed_rules: what no school sets any more (issue 586). The office sends no reminder of missing plans, families always see the
-- offerings by time windows, and the reminders of open completions are always the same three (REQ-CUST-ACAD-012, -059, -018).
DROP TABLE plan_reminders;
DROP TABLE completion_reminder_settings;
ALTER TABLE epoch_timetable_settings DROP COLUMN families;

-- Two epochs of a school year never overlap (REQ-CUST-ACAD-006). One that ran into the next ends the day before it, its closing week with it.
ALTER TABLE epochs DROP CONSTRAINT epochs_no_overlap;
UPDATE epochs e SET active_period = daterange(lower(e.active_period), n.starts),
       closing_week = CASE WHEN lower(e.closing_week) < n.starts THEN e.closing_week * daterange(NULL, n.starts) ELSE daterange(n.starts - 1, n.starts) END
FROM (SELECT x.epoch_id, min(lower(y.active_period)) AS starts
      FROM epochs x JOIN epochs y ON y.academic_year_id = x.academic_year_id AND y.active_period && x.active_period AND lower(y.active_period) > lower(x.active_period)
      GROUP BY x.epoch_id) n
WHERE n.epoch_id = e.epoch_id;
ALTER TABLE epochs DROP COLUMN override_reason, DROP COLUMN override_by, DROP COLUMN override_at;
ALTER TABLE epochs ADD CONSTRAINT epochs_no_overlap EXCLUDE USING gist (academic_year_id WITH =, active_period WITH &&);
COMMENT ON TABLE epochs IS 'retention: ACADEMIC (the school year''s epochs)';
