-- 0418_meals_flat_rate: who enters the weekdays, how the lunch is billed, and the lunch of the staff by weekday (REQ-CUST-OPS-003, REQ-CUST-OPS-004,
-- REQ-CUST-OPS-014, slice 7B.6; UJ-03.S87, S90, E87, E88). The defaults are what held before, so the previous binary goes on as it did.
ALTER TABLE meal_settings ADD COLUMN weekdays_by text NOT NULL DEFAULT 'FAMILY' CHECK (weekdays_by IN ('FAMILY', 'OFFICE'));
COMMENT ON COLUMN meal_settings.weekdays_by IS 'who enters the weekdays of a subscription: the family and the office, or the office alone';

-- How a day of lunch is billed from the first day of a month on; the latest row that is not after a day holds for it.
CREATE TABLE meal_billing (
    valid_from date PRIMARY KEY CHECK (extract(day FROM valid_from) = 1),
    mode       text NOT NULL CHECK (mode IN ('PER_MEAL', 'FLAT', 'NONE'))
);
COMMENT ON TABLE meal_billing IS 'retention: NONE (no personal data)';
INSERT INTO meal_billing (valid_from, mode) VALUES ('0001-01-01', 'PER_MEAL');

-- What a month costs by the number of weekdays; weekdays 0 is a single meal of somebody who has no subscription in the month.
CREATE TABLE meal_flat_rates (
    valid_from         date     NOT NULL REFERENCES meal_billing (valid_from) ON DELETE CASCADE,
    weekdays           smallint NOT NULL CHECK (weekdays BETWEEN 0 AND 5),
    price_rappen       bigint   NOT NULL CHECK (price_rappen BETWEEN 0 AND 1000000 AND price_rappen % 5 = 0),
    staff_price_rappen bigint   NOT NULL CHECK (staff_price_rappen BETWEEN 0 AND 1000000 AND staff_price_rappen % 5 = 0),
    PRIMARY KEY (valid_from, weekdays)
);
COMMENT ON TABLE meal_flat_rates IS 'retention: NONE (no personal data)';

-- The lunch of an adult by weekday (bit 0 Monday … bit 4 Friday): a member of the staff by her account, or somebody of the staff plan without a login.
-- A weekly row of staff_meals is a day without lunch, any other one is a single day more.
CREATE TABLE staff_subscriptions (
    subscription_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id         uuid        REFERENCES users (user_id) ON DELETE CASCADE,
    member_id       uuid        REFERENCES staff_members (member_id) ON DELETE CASCADE,
    weekdays        smallint    NOT NULL CHECK (weekdays BETWEEN 1 AND 31),
    menu            text        NOT NULL CHECK (menu IN ('STANDARD', 'VEGETARIAN', 'VEGAN')),
    site_id         uuid        REFERENCES sites (site_id),
    first_day       date        NOT NULL,
    last_day        date        CHECK (last_day >= first_day),
    created_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL,
    CHECK (num_nonnulls(user_id, member_id) = 1),
    CONSTRAINT staff_subscriptions_one_at_a_time EXCLUDE USING gist (coalesce(user_id, member_id) WITH =, daterange(first_day, last_day, '[]') WITH &&)
);
CREATE INDEX staff_subscriptions_member ON staff_subscriptions (member_id) WHERE member_id IS NOT NULL;
CREATE INDEX staff_subscriptions_site ON staff_subscriptions (site_id) WHERE site_id IS NOT NULL;
CREATE INDEX staff_subscriptions_created_by ON staff_subscriptions (created_by);
COMMENT ON TABLE staff_subscriptions IS 'retention: OPERATIONAL (deleted one year after the end of its school year; the billing line stays)';

-- Somebody without a login has days of her own too. weekly: the row takes a day out of the weekly lunch, and is billed all the same when that came after
-- the cutoff; any other row is a single meal, which stays after it was cancelled only when that was late.
ALTER TABLE staff_meals ALTER COLUMN user_id DROP NOT NULL;
ALTER TABLE staff_meals
    ADD COLUMN member_id      uuid    REFERENCES staff_members (member_id) ON DELETE CASCADE,
    ADD COLUMN weekly         boolean NOT NULL DEFAULT false,
    ADD COLUMN cancelled_late boolean NOT NULL DEFAULT true,
    ADD CONSTRAINT staff_meals_one_person CHECK (num_nonnulls(user_id, member_id) = 1 AND (kind = 'STAFF' OR user_id IS NOT NULL)),
    ADD CONSTRAINT staff_meals_weekly CHECK (NOT weekly OR (kind = 'STAFF' AND cancelled_at IS NOT NULL));
CREATE UNIQUE INDEX staff_meals_member ON staff_meals (member_id, meal_date) WHERE kind = 'STAFF' AND cancelled_at IS NULL;
CREATE UNIQUE INDEX staff_meals_weekly_day ON staff_meals (coalesce(user_id, member_id), meal_date) WHERE weekly;

-- The meals of the staff are billed by the ledger too: every line names its account and its day.
UPDATE billable_lines SET account_key = 'DAY:' || to_char(service_from, 'YYYY-MM-DD'), service_days = ARRAY[service_from]
WHERE debtor_user_id IS NOT NULL AND kind IN ('meals.staff', 'meals.adjustment') AND account_key IS NULL AND quantity = 1;
