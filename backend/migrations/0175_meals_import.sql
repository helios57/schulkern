-- 0175_meals_import: a subscription whose weekdays nobody has chosen yet (slice 3A.7; REQ-CUST-OPS-018; UJ-03.S14, E13). The one-time
-- import knows only the number of meals per week and starts on the first meal weekdays of the site. The previous binary leaves the
-- column at its default.
ALTER TABLE meal_subscriptions ADD COLUMN weekdays_unconfirmed boolean NOT NULL DEFAULT false;
