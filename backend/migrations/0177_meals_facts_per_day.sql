-- 0177_meals_facts_per_day: what the lunch bills follows from the facts of each day (REQ-CUST-OPS-004; UJ-03.S12, S13, S15; DATA-MODEL
-- §4): prices and meal weekdays hold from a day on, a waived meal is a fact of the student's day, and every line names the account in
-- which lines correct each other. The feature is off everywhere, so no row of the old shape is in use.
ALTER TABLE billable_lines ADD COLUMN account_key text CHECK (account_key <> '');
COMMENT ON COLUMN billable_lines.account_key IS 'what the lines of a student with the same key bill together: a feature writes the difference between the target of the key and its lines ("YEAR:2026:2", "MONTH:2026-11", "DAY:2026-11-12")';

-- The price of a meal and of a staff meal from a day on; the row with the latest day that is not after a meal is its price.
CREATE TABLE meal_prices (
    valid_from         date   PRIMARY KEY,
    price_rappen       bigint NOT NULL CHECK (price_rappen BETWEEN 0 AND 100000 AND price_rappen % 5 = 0),
    staff_price_rappen bigint NOT NULL CHECK (staff_price_rappen BETWEEN 0 AND 100000 AND staff_price_rappen % 5 = 0)
);
COMMENT ON TABLE meal_prices IS 'retention: NONE (no personal data)';
INSERT INTO meal_prices (valid_from, price_rappen, staff_price_rappen) SELECT '0001-01-01', price_rappen, staff_price_rappen FROM meal_settings;
ALTER TABLE meal_settings DROP COLUMN price_rappen, DROP COLUMN staff_price_rappen;

ALTER TABLE meal_weekdays ADD COLUMN valid_from date NOT NULL DEFAULT '0001-01-01';
ALTER TABLE meal_weekdays DROP CONSTRAINT meal_weekdays_site_id_key;
ALTER TABLE meal_weekdays ADD CONSTRAINT meal_weekdays_site_day_key UNIQUE NULLS NOT DISTINCT (site_id, valid_from);

ALTER TABLE meal_day_overrides ADD COLUMN waived_at timestamptz;
UPDATE meal_day_overrides SET waived_at = cancelled_at WHERE waived_line_id IS NOT NULL;
ALTER TABLE meal_day_overrides DROP CONSTRAINT meal_day_overrides_extra_check;
ALTER TABLE meal_day_overrides DROP COLUMN waived_line_id, DROP COLUMN line_id;
ALTER TABLE meal_day_overrides
    ADD CONSTRAINT meal_day_overrides_extra_check CHECK (extra = (menu IS NOT NULL) AND (extra OR cancelled_at IS NOT NULL)),
    ADD CONSTRAINT meal_day_overrides_waived_check CHECK (waived_at IS NULL OR cancelled_at IS NOT NULL);
