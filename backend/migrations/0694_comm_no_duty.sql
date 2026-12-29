-- No feature tells who is on duty, so no conversation goes to a duty and no message is urgent.
ALTER TABLE threads DROP CONSTRAINT threads_kind_check;
ALTER TABLE threads DROP COLUMN duty, DROP COLUMN duty_name;
ALTER TABLE threads ADD CONSTRAINT threads_kind_check CHECK (kind IN ('TEACHER', 'OFFICE', 'FINANCE'));
ALTER TABLE messages DROP COLUMN urgent;
-- The telephone list with a consent for every number: the list of the entries (phone_entries) took its place.
DROP TABLE phone_list_consents;
