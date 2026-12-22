-- 0170_meals_subscriptions: the feature meals and the billable lines of core (slice 3A.1; REQ-CUST-OPS-003, REQ-CUST-OPS-004,
-- REQ-CUST-OPS-005; UJ-03.S11, E16; ADR-23, ADR-24, DATA-MODEL §4). The previous binary neither reads nor writes these tables.

-- Core: what a feature bills (ADR-24). finance turns the lines into invoices, or the BillingSink exports them; either consumes a line
-- once (consumed_at). A line is about a student (her guardians with billing pay), a staff member (she pays herself) or a cost centre
-- of the school (nobody pays). A credit is a line with a negative unit price. The text and the calculation are what an invoice prints.
CREATE TABLE billable_lines (
    line_id          uuid         PRIMARY KEY DEFAULT uuidv7(),
    kind             text         NOT NULL CHECK (kind ~ '^[a-z][a-z0-9]*\.[a-z_]+$'),
    student_id       uuid         REFERENCES students (student_id),
    debtor_user_id   uuid         REFERENCES users (user_id),
    cost_centre      text         CHECK (cost_centre <> ''),
    site_id          uuid         REFERENCES sites (site_id),
    source_id        uuid,
    period_from      date         NOT NULL,
    period_to        date         NOT NULL,
    service_from     date         NOT NULL,
    service_to       date         NOT NULL,
    quantity         integer      NOT NULL CHECK (quantity > 0),
    quantity_full    integer,
    unit_rappen      bigint       NOT NULL,
    discount_percent numeric(5,2) NOT NULL DEFAULT 0 CHECK (discount_percent BETWEEN 0 AND 100),
    amount_rappen    bigint       NOT NULL,
    text             text         NOT NULL CHECK (text <> ''),
    calculation      text         NOT NULL,
    created_by       uuid         REFERENCES users (user_id) ON DELETE SET NULL,
    created_at       timestamptz  NOT NULL,
    consumed_at      timestamptz,
    CHECK (num_nonnulls(student_id, debtor_user_id, cost_centre) = 1),
    CHECK (period_from <= period_to AND service_from <= service_to)
);
CREATE INDEX billable_lines_student ON billable_lines (student_id, service_from);
CREATE INDEX billable_lines_source ON billable_lines (source_id);
CREATE INDEX billable_lines_open ON billable_lines (service_from) WHERE consumed_at IS NULL;
COMMENT ON TABLE billable_lines IS 'retention: FINANCIAL (the basis of an invoice or of the export to the school''s accounting)';

-- The rules of the lunch, one row; the values are where a new school starts, and the school admin changes them (slice 3A.2).
CREATE TABLE meal_settings (
    only_row     boolean     PRIMARY KEY DEFAULT true CHECK (only_row),
    price_rappen bigint      NOT NULL CHECK (price_rappen BETWEEN 0 AND 100000 AND price_rappen % 5 = 0),
    cutoff       time        NOT NULL,
    periods      text[]      NOT NULL CHECK (cardinality(periods) > 0
                                             AND periods <@ ARRAY['YEAR', 'UNTIL_CHRISTMAS', 'UNTIL_EASTER', 'MONTH', 'QUARTER']),
    row_version  bigint      NOT NULL DEFAULT 1
);
INSERT INTO meal_settings (price_rappen, cutoff, periods) VALUES (950, '08:00', ARRAY['YEAR', 'UNTIL_CHRISTMAS', 'UNTIL_EASTER']);
COMMENT ON TABLE meal_settings IS 'retention: NONE (no personal data)';

-- A subscription holds on its days with its weekdays (bit 0 Monday … bit 4 Friday). A subscription is never rewritten once it is billed:
-- a change ends the row and starts the next one, so the kitchen list of a past day and every line keep their basis.
CREATE TABLE meal_subscriptions (
    subscription_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id      uuid        NOT NULL REFERENCES students (student_id),
    weekdays        smallint    NOT NULL CHECK (weekdays BETWEEN 1 AND 31),
    menu            text        NOT NULL CHECK (menu IN ('STANDARD', 'VEGETARIAN', 'VEGAN')),
    period_kind     text        NOT NULL CHECK (period_kind IN ('YEAR', 'UNTIL_CHRISTMAS', 'UNTIL_EASTER', 'MONTH', 'QUARTER')),
    first_day       date        NOT NULL,
    last_day        date,
    created_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL,
    CHECK (last_day IS NULL OR last_day >= first_day),
    CHECK (last_day IS NOT NULL OR period_kind IN ('MONTH', 'QUARTER')),
    CONSTRAINT meal_subscriptions_one_at_a_time EXCLUDE USING gist (student_id WITH =, daterange(first_day, last_day, '[]') WITH &&)
);
COMMENT ON TABLE meal_subscriptions IS 'retention: OPERATIONAL (deleted one year after the end of its school year)';

-- A single day of a child that differs from her subscription: a meal cancelled (cancelled_at, late after the cutoff), and waived.
CREATE TABLE meal_day_overrides (
    override_id     uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id      uuid        NOT NULL REFERENCES students (student_id),
    meal_date       date        NOT NULL,
    cancelled_at    timestamptz,
    cancelled_late  boolean     NOT NULL DEFAULT false,
    waived_line_id  uuid        REFERENCES billable_lines (line_id),
    changed_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    row_version     bigint      NOT NULL DEFAULT 1,
    UNIQUE (student_id, meal_date),
    CHECK (waived_line_id IS NULL OR cancelled_at IS NOT NULL),
    CHECK (NOT cancelled_late OR cancelled_at IS NOT NULL)
);
CREATE INDEX meal_day_overrides_date ON meal_day_overrides (meal_date);
COMMENT ON TABLE meal_day_overrides IS 'retention: OPERATIONAL (deleted one year after the end of its school year)';
