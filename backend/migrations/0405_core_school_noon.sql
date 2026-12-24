-- 0405_core_school_noon: when the school's morning ends and its afternoon begins (REQ-CUST-GOV-024, REQ-CUST-OPS-001; UJ-17.S24): one time for
-- every weekday and grid, a setting beside the time windows. Whoever is absent for a half-day is expected from here on, or until here. The
-- previous binary neither reads nor writes it.
ALTER TABLE school_settings ADD COLUMN noon time NOT NULL DEFAULT '12:00' CHECK (noon BETWEEN '09:00' AND '16:00');
