-- 0172_meals_reduction: the percentage reduction of a subscription with its reason (slice 3A.3; REQ-CUST-OPS-004, REQ-CUST-FIN-002;
-- UJ-03.S13, E14). It is the mechanism of the reductions of REQ-CUST-FIN-002 for the lunch. The previous binary writes none, which the
-- default allows.
ALTER TABLE meal_subscriptions
    ADD COLUMN discount_percent numeric(5,2) NOT NULL DEFAULT 0 CHECK (discount_percent BETWEEN 0 AND 100),
    ADD COLUMN discount_reason  text         CHECK (discount_reason <> '' AND char_length(discount_reason) <= 500),
    ADD CONSTRAINT meal_subscriptions_discount_check CHECK ((discount_percent = 0) = (discount_reason IS NULL));
