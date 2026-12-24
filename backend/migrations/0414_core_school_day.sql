-- 0414_core_school_day: when the school day begins and ends, and for how long before and after a border of its parts the lists also show the people of
-- the neighbouring part (*Übergang*; REQ-CUST-GOV-054, slice 7B.3; UJ-09.S82). The service checks that the midday lies inside the day: the previous
-- binary saves the midday alone.
ALTER TABLE school_settings
    ADD COLUMN day_from        time     NOT NULL DEFAULT '07:30',
    ADD COLUMN day_until       time     NOT NULL DEFAULT '16:00',
    ADD COLUMN overlap_minutes smallint NOT NULL DEFAULT 30 CHECK (overlap_minutes BETWEEN 0 AND 60),
    ADD CONSTRAINT school_settings_day CHECK (day_from < day_until);
UPDATE school_settings SET day_until = greatest(day_until, coalesce(midday_until, noon) + interval '30 minutes');
