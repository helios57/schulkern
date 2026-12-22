-- 0272_meals_ended_on_purpose: a subscription that somebody ended keeps its end through every change, while one that ends only because another
-- is planned after it goes on when that one is taken back (REQ-CUST-OPS-003; UJ-03.S15, S17). The previous binary ends without the mark.
ALTER TABLE meal_subscriptions ADD COLUMN ended boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT meal_subscriptions_ended_check CHECK (NOT ended OR last_day IS NOT NULL);
COMMENT ON COLUMN meal_subscriptions.ended IS 'the last day was set as the end of the lunch: a change keeps it, only staff take it back';
