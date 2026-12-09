-- 0106_epochs_offering_own_time: an offering with its own start and end time instead of time windows
-- (slice 2A.12, feature epochs; UJ-14.S25, E17, E18; DATA-MODEL §4, ADR-27). starts_at and ends_at are
-- a time of day to the minute (the service writes whole minutes); an offering has windows or its own
-- time, never both: with an own time weekday is set and first_window and last_window are NULL. The
-- previous binary neither reads nor writes the columns; its inserts get NULL, which is windows or no
-- fixed time as before.
ALTER TABLE module_offerings
    ADD COLUMN starts_at time,
    ADD COLUMN ends_at   time,
    DROP CONSTRAINT module_offerings_check,
    ADD CONSTRAINT module_offerings_time_check CHECK (
        (weekday IS NULL AND first_window IS NULL AND last_window IS NULL AND starts_at IS NULL AND ends_at IS NULL)
        OR (weekday IS NOT NULL AND first_window IS NOT NULL AND last_window IS NOT NULL AND starts_at IS NULL AND ends_at IS NULL)
        OR (weekday IS NOT NULL AND first_window IS NULL AND last_window IS NULL AND starts_at IS NOT NULL AND ends_at IS NOT NULL AND ends_at > starts_at));
