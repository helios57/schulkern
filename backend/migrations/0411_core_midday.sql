-- 0411_core_midday: the parts of a school day (REQ-CUST-GOV-054, slice 7B.1; UJ-03.S86, E86): from when to when the midday lasts, one time for every
-- weekday. What is before it is the morning, what is after it the afternoon. Both NULL: the school has no midday. *Mittag* (noon, 0405), the
-- instant at which a half-day of absence begins or ends, lies inside it: a school that has moved it gets a midday around it. The service checks it
-- afterwards, because the previous binary saves noon alone.
ALTER TABLE school_settings
    ADD COLUMN midday_from  time DEFAULT '12:00',
    ADD COLUMN midday_until time DEFAULT '13:30',
    ADD CONSTRAINT school_settings_midday CHECK ((midday_from IS NULL) = (midday_until IS NULL) AND midday_from < midday_until);
UPDATE school_settings SET midday_from = least(midday_from, noon), midday_until = greatest(midday_until, noon);
