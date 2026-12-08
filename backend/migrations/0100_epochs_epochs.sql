-- 0100_epochs_epochs: the epochs of the school year and the workload bands (slice 2A.1, feature epochs;
-- REQ-CUST-ACAD-006, REQ-CUST-GOV-021, REQ-CUST-GOV-024; UJ-17.S29, E14, E15, E26; DATA-MODEL §4, ADR-27). Every
-- instant is a value from clock.Clock passed as a parameter (REQ-TECH-SYS-007).
--
-- The workload bands are a school setting (DATA-MODEL §4, workload): three bands of weekly hours
-- (WS), each as its lowest and highest value, in order (band 1 low, band 1 high, band 2 low, …). A
-- fixed value has both the same. The lowest value is the minimum of a plan. The school admin edits
-- them in the school settings while the epochs feature is on. The previous binary neither reads nor
-- writes the column.
ALTER TABLE school_settings
    ADD COLUMN workload_bands numeric(3,1)[] NOT NULL DEFAULT '{16,18,22,24,28,28}'
        CHECK (cardinality(workload_bands) = 6 AND array_position(workload_bands, NULL) IS NULL);

-- An epoch of a school year (*Epoche*): its days (active_period, both ends as school days, upper
-- exclusive), the enrolment window as instants (it closes at a time of day, 18:00 by default), the
-- closing week inside the epoch, and the seed of the draw at window close (random, set when the epoch
-- is created). Its state follows from these dates alone and is never stored. Epochs of one year may
-- overlap only with a reason of the school admin (EPOCHS_OVERLAP, ADR-23): the override columns. The
-- epochs go with their year: the previous binary's demo reset deletes the years.
CREATE TABLE epochs (
    epoch_id         uuid      PRIMARY KEY DEFAULT uuidv7(),
    academic_year_id uuid      NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    number           smallint  NOT NULL CHECK (number BETWEEN 1 AND 20),
    active_period    daterange NOT NULL CHECK (NOT isempty(active_period) AND lower(active_period) IS NOT NULL AND upper(active_period) IS NOT NULL),
    enrolment_window tstzrange NOT NULL CHECK (NOT isempty(enrolment_window) AND lower(enrolment_window) IS NOT NULL AND upper(enrolment_window) IS NOT NULL),
    closing_week     daterange NOT NULL CHECK (NOT isempty(closing_week)),
    draw_seed        bigint    NOT NULL,
    override_reason  text      CHECK (override_reason IS NULL OR (override_reason <> '' AND char_length(override_reason) <= 500)),
    override_by      uuid      REFERENCES users (user_id) ON DELETE SET NULL,
    override_at      timestamptz,
    UNIQUE (academic_year_id, number),
    CHECK (closing_week <@ active_period)
);

COMMENT ON TABLE epochs IS 'retention: ACADEMIC (the school year''s epochs; override_by names the school admin who allowed an overlap)';
