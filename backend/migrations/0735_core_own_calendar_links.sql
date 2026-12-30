-- 0735_core_own_calendar_links: a calendar link belongs to an account, and only the person herself makes and renews it (issue 586; REQ-CUST-COMM-009). The links the
-- office made for children without a login end; one it made for an account stays that account's.
DROP TRIGGER ical_feeds_follow_account ON students;
DROP FUNCTION ical_feeds_follow_account();
DELETE FROM ical_feeds WHERE student_id IS NOT NULL;
ALTER TABLE ical_feeds DROP COLUMN student_id, ALTER COLUMN user_id SET NOT NULL;
DELETE FROM notifications WHERE kind IN ('core.calendar_renewed', 'core.student_calendar_renewed');
