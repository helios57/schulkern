-- 0670_core_chore_rules: the chore lists by the rules of each level (REQ-CUST-OPS-040 to -044; issues #520, #205). A level keeps its chores by class, as before,
-- or by site and level, distributes them for school weeks, for an epoch or for a day, and checks them never, by the week or by the day. A level without a row
-- has the defaults, which are what the lists of 0043 did. The previous binary writes neither of the new columns: a row without them is one of a class.

CREATE TABLE chore_rules (
    level_id    uuid    PRIMARY KEY REFERENCES school_levels (level_id) ON DELETE CASCADE,
    by_level    boolean NOT NULL DEFAULT false,
    period      text    NOT NULL DEFAULT 'WEEKS' CHECK (period IN ('WEEKS', 'EPOCH', 'DAY')),
    checking    text    NOT NULL DEFAULT 'WEEKLY' CHECK (checking IN ('NONE', 'WEEKLY', 'DAILY')),
    parents     boolean NOT NULL DEFAULT true,
    -- Whoever skips a chore has it again, and the extra chore of her list with it (chores.extra).
    again       boolean NOT NULL DEFAULT false,
    -- The day from which on that holds: what was skipped before it brings nothing. NULL: from the beginning.
    again_since date,
    row_version bigint  NOT NULL DEFAULT 1,
    CONSTRAINT chore_rules_checking_fits CHECK (checking = 'NONE' OR (checking = 'WEEKLY') = (period = 'WEEKS') AND (checking = 'DAILY') = (period = 'DAY')),
    CONSTRAINT chore_rules_again_fits CHECK (NOT again OR checking = 'DAILY')
);
COMMENT ON TABLE chore_rules IS 'retention: NONE (a school setting, no personal data)';

-- A chore belongs to a class in a school year, or to a level at a site (without one while the school has no sites), where the list stays from year to year.
-- weekdays: bit 0 Monday to bit 4 Friday; parts: bit 0 morning, 1 midday, 2 afternoon; seats: how many children it takes, 0 for no number.
-- stands_in: who has it takes the place of whoever is missing. extra: what a skipped chore brings beside itself,
-- extra_since: from which day on (NULL: from the beginning).
ALTER TABLE chores
    ALTER COLUMN class_id DROP NOT NULL,
    ALTER COLUMN academic_year_id DROP NOT NULL,
    ADD COLUMN site_id   uuid     REFERENCES sites (site_id) ON DELETE CASCADE,
    ADD COLUMN level_id  uuid     REFERENCES school_levels (level_id) ON DELETE CASCADE,
    ADD COLUMN weekdays  smallint NOT NULL DEFAULT 31 CHECK (weekdays BETWEEN 1 AND 31),
    ADD COLUMN parts     smallint NOT NULL DEFAULT 0 CHECK (parts BETWEEN 0 AND 7),
    ADD COLUMN seats     smallint NOT NULL DEFAULT 0 CHECK (seats BETWEEN 0 AND 30),
    ADD COLUMN stands_in boolean  NOT NULL DEFAULT false,
    ADD COLUMN extra     boolean  NOT NULL DEFAULT false,
    ADD COLUMN extra_since date,
    ADD CONSTRAINT chores_group_check CHECK ((class_id IS NOT NULL) = (academic_year_id IS NOT NULL) AND (class_id IS NULL) = (level_id IS NOT NULL) AND (class_id IS NULL OR site_id IS NULL)),
    ADD CONSTRAINT chores_one_kind CHECK (NOT (stands_in AND extra));
-- A name is free again when its chore was taken off the list.
ALTER TABLE chores DROP CONSTRAINT chores_class_id_academic_year_id_name_key;
CREATE UNIQUE INDEX chores_name_idx ON chores (class_id, academic_year_id, level_id, site_id, name) NULLS NOT DISTINCT WHERE archived_at IS NULL;
CREATE UNIQUE INDEX chores_extra_idx ON chores (class_id, academic_year_id, level_id, site_id) NULLS NOT DISTINCT WHERE extra AND archived_at IS NULL;
CREATE INDEX chores_site_idx ON chores (site_id);

-- An assignment is for school weeks, for an epoch (term_id, an ID of the feature that keeps the epochs; without a chore: she has none in it) or for a day. One for
-- a day in a list by the epoch is whoever stands in that day. skipped: NULL while nobody has said anything, which counts as done once the day is over.
-- parts: the parts of the day that the chore had on a day that is over, when they were changed since. again_of: the skipped one that it makes good, extra: it comes on top of that and is not counted. waived: the team asks for nothing more after this one.
ALTER TABLE chore_assignments
    ALTER COLUMN chore_id DROP NOT NULL,
    ALTER COLUMN first_week DROP NOT NULL,
    ALTER COLUMN last_week DROP NOT NULL,
    ADD COLUMN term_id  uuid,
    ADD COLUMN day      date CHECK (extract(isodow FROM day) <= 5),
    ADD COLUMN skipped  boolean,
    ADD COLUMN extra    boolean NOT NULL DEFAULT false,
    ADD COLUMN waived   boolean NOT NULL DEFAULT false,
    ADD COLUMN parts    smallint CHECK (parts BETWEEN 0 AND 7),
    ADD COLUMN again_of uuid REFERENCES chore_assignments (assignment_id) ON DELETE SET NULL,
    ADD CONSTRAINT chore_assignments_one_period CHECK (num_nonnulls(first_week, term_id, day) = 1 AND (first_week IS NULL) = (last_week IS NULL)),
    ADD CONSTRAINT chore_assignments_chore_or_none CHECK (chore_id IS NOT NULL OR term_id IS NOT NULL),
    ADD CONSTRAINT chore_assignments_said_of_a_day CHECK (day IS NOT NULL OR skipped IS NULL AND NOT extra AND NOT waived AND parts IS NULL AND again_of IS NULL);
CREATE UNIQUE INDEX chore_assignments_term_idx ON chore_assignments (student_id, term_id) WHERE term_id IS NOT NULL;
CREATE UNIQUE INDEX chore_assignments_day_idx ON chore_assignments (chore_id, day, student_id) WHERE day IS NOT NULL;
CREATE INDEX chore_assignments_again_idx ON chore_assignments (again_of);
