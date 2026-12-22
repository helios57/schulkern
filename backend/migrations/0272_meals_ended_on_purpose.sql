-- 0272_meals_ended_on_purpose: the day on which somebody ended the lunch stands on the subscription and on every one that follows it, also on one
-- that ends earlier by itself (until Christmas), so no change loses it; one that ends only because another is planned after it has none and goes
-- on when that one is taken back (REQ-CUST-OPS-003; UJ-03.S15, S17). The previous binary ends without the day.
ALTER TABLE meal_subscriptions ADD COLUMN ended_on date,
    ADD CONSTRAINT meal_subscriptions_ended_check CHECK (ended_on IS NULL OR last_day <= ended_on AND last_day IS NOT NULL);
COMMENT ON COLUMN meal_subscriptions.ended_on IS 'the end of the lunch that somebody set: a change keeps it, only staff take it back';
