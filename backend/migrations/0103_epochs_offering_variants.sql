-- 0103_epochs_offering_variants: the minimum of places of an offering (slice 2A.5, feature epochs;
-- UJ-14.E9; DATA-MODEL §4). min_participants NULL is no minimum; a minimum never exceeds the maximum
-- (the service reports it as INVALID_ARGUMENT "min_participants"). The previous binary neither reads
-- nor writes the column. The group, topic, pass mark and second teacher follow with their slices.
ALTER TABLE module_offerings
    ADD COLUMN min_participants integer CHECK (min_participants BETWEEN 1 AND 999),
    ADD CONSTRAINT module_offerings_min_max CHECK (min_participants IS NULL OR max_participants IS NULL OR min_participants <= max_participants);
