-- 0723_meals_flat_rate_only: a month of the lunch costs a flat rate and nothing else (issue 586). The billing per meal, the percentage reduction, the goodwill
-- for a single meal, the billing periods, the weekly menu and the import of the subscriptions are gone.

-- Until a school enters its amounts a month costs nothing, and a single meal what a meal cost.
INSERT INTO meal_flat_rates (valid_from, weekdays, price_rappen, staff_price_rappen)
SELECT b.valid_from, w, CASE WHEN w = 0 AND b.mode = 'PER_MEAL' THEN p.price_rappen ELSE 0 END, CASE WHEN w = 0 AND b.mode = 'PER_MEAL' THEN p.staff_price_rappen ELSE 0 END
FROM meal_billing b, generate_series(0, 5) w, (SELECT price_rappen, staff_price_rappen FROM meal_prices ORDER BY valid_from DESC LIMIT 1) p
WHERE b.mode <> 'FLAT'
ON CONFLICT (valid_from, weekdays) DO UPDATE SET price_rappen = excluded.price_rappen, staff_price_rappen = excluded.staff_price_rappen;
ALTER TABLE meal_flat_rates DROP CONSTRAINT meal_flat_rates_valid_from_fkey,
    ADD CONSTRAINT meal_flat_rates_first_of_month CHECK (extract(day FROM valid_from) = 1);
DROP TABLE meal_billing, meal_prices, menu_dishes, menus;

-- What was billed per meal and has not left goes; an account of which something has left stays as it is.
DELETE FROM billable_lines l
WHERE l.kind LIKE 'meals.%' AND l.account_key IS NOT NULL AND l.account_key !~ '^(DAY|FLAT):' AND l.consumed_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM billable_lines o WHERE o.account_key = l.account_key AND o.consumed_at IS NOT NULL
                  AND (o.student_id, o.debtor_user_id) IS NOT DISTINCT FROM (l.student_id, l.debtor_user_id));
ALTER TABLE billable_lines DROP COLUMN quantity_full;
COMMENT ON COLUMN billable_lines.account_key IS 'what the lines of a person with the same key bill together, one line at a time: a month ("FLAT:2026-11") or a single day ("DAY:2026-11-12")';

-- A single meal that was waived is not billed.
UPDATE meal_day_overrides SET cancelled_late = false, absent_late = false WHERE waived_at IS NOT NULL AND extra;
ALTER TABLE meal_day_overrides DROP COLUMN absence_over, DROP COLUMN waived_at;

-- A subscription goes on until somebody ends it. The end of a period is its end, unless the next one follows at once.
UPDATE meal_subscriptions s SET ended_on = last_day
WHERE last_day IS NOT NULL AND ended_on IS NULL
  AND NOT EXISTS (SELECT 1 FROM meal_subscriptions n WHERE n.student_id = s.student_id AND n.first_day = s.last_day + 1);
ALTER TABLE meal_subscriptions DROP COLUMN period_kind, DROP COLUMN discount_percent, DROP COLUMN discount_reason, DROP COLUMN weekdays_unconfirmed;
ALTER TABLE meal_settings DROP COLUMN periods;

DELETE FROM notifications WHERE kind IN ('meals.reduced', 'meals.waived', 'meals.year');
DELETE FROM sync_runs WHERE kind = 'meals';
