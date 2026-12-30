-- The check-in has one way (REQ-CUST-SAFE-001): every child is open until somebody of the team ticks her. How often somebody was away or late in a school year is
-- counted nowhere any more. The result of every half-day stays; what a finished list held of a child who was there by default says nothing now.
ALTER TABLE roll_call_rules DROP COLUMN ticking;
ALTER TABLE roll_call_settings DROP COLUMN late_count, DROP COLUMN late_weeks;
UPDATE roll_call_results SET held = '' WHERE held IN ('HERE', 'BEEN');
ALTER TABLE roll_call_results DROP CONSTRAINT roll_call_results_held_check, ADD CONSTRAINT roll_call_results_held_check CHECK (held IN ('', 'OPEN', 'EXCUSED'));
