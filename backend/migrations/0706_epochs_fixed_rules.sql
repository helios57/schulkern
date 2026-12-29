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
-- Which of two that begin on the same day is the wrong one only the school knows.
DO $$
DECLARE pairs text;
BEGIN
    SELECT string_agg(format('%s: epoch %s (%s to %s) and epoch %s (%s to %s)', a.name, x.number, lower(x.active_period), upper(x.active_period) - 1, y.number, lower(y.active_period),
                             upper(y.active_period) - 1), '; ' ORDER BY a.name, x.number, y.number) INTO pairs
    FROM epochs x JOIN epochs y ON y.academic_year_id = x.academic_year_id AND y.number > x.number AND y.active_period && x.active_period
    JOIN academic_years a ON a.academic_year_id = x.academic_year_id;
    IF pairs IS NOT NULL THEN
        RAISE EXCEPTION 'two epochs of a school year begin on the same day, and epochs do not overlap any more: %', pairs
            USING HINT = 'Nothing was changed. Start the version before this one, give one of the two epochs another first day or delete it, and start this version again.';
    END IF;
END $$;
ALTER TABLE epochs DROP COLUMN override_reason, DROP COLUMN override_by, DROP COLUMN override_at;
ALTER TABLE epochs ADD CONSTRAINT epochs_no_overlap EXCLUDE USING gist (academic_year_id WITH =, active_period WITH &&);
COMMENT ON TABLE epochs IS 'retention: ACADEMIC (the school year''s epochs)';
