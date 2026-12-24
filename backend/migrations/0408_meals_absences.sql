-- 0408_meals_absences: a lunch that an absence takes away (REQ-CUST-OPS-002, -003, REQ-CUST-SAFE-012; UJ-03.S2, E4, E6; DATA-MODEL §3). The row of a day
-- holds two facts that know nothing of each other: cancelled_at, what somebody decided by hand, as if no absence existed, and absent_at, since when
-- the child is reported absent for all of her half-days. She eats when neither is set. absence_over: the absence was withdrawn, but the meal was credited
-- meanwhile, so it does not come back by itself; the office can sign her in again. waiver_untold are the accounts that a waiver of an absent
-- child must not reach before the day is over; until then it is not on the bill, and waiver_message is the text for them.
ALTER TABLE meal_day_overrides
    ADD COLUMN absent_at timestamptz,
    ADD COLUMN absent_late boolean NOT NULL DEFAULT false CHECK (NOT absent_late OR absent_at IS NOT NULL),
    ADD COLUMN absence_over boolean NOT NULL DEFAULT false CHECK (NOT absence_over OR (absent_at IS NOT NULL AND waived_at IS NOT NULL)),
    ADD COLUMN waiver_untold uuid[] CHECK (waiver_untold IS NULL OR waived_at IS NOT NULL),
    ADD COLUMN waiver_message text CHECK (waiver_message IS NULL OR waiver_untold IS NOT NULL);
ALTER TABLE meal_day_overrides DROP CONSTRAINT meal_day_overrides_extra_check, DROP CONSTRAINT meal_day_overrides_waived_check;
ALTER TABLE meal_day_overrides
    ADD CONSTRAINT meal_day_overrides_extra_check CHECK (extra = (menu IS NOT NULL) AND (extra OR cancelled_at IS NOT NULL OR absent_at IS NOT NULL)),
    ADD CONSTRAINT meal_day_overrides_waived_check CHECK (waived_at IS NULL OR cancelled_at IS NOT NULL OR absent_at IS NOT NULL);
