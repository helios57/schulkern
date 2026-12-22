-- 0182_core_office_calendars: the calendar subscription of a student without a login, made by the office (slice 5A.4;
-- REQ-CUST-COMM-009; UJ-17.S44). A subscription belongs either to an account, as before, or to a student who has none; when
-- she gets an account, hers goes with her, so there is never a second one next to it. The previous binary joins the account and
-- answers 404 for the new kind of row until it is replaced.
ALTER TABLE ical_feeds
    ALTER COLUMN user_id DROP NOT NULL,
    ADD COLUMN student_id uuid UNIQUE REFERENCES students (student_id) ON DELETE CASCADE,
    ADD CONSTRAINT ical_feeds_one_owner CHECK ((user_id IS NULL) <> (student_id IS NULL)),
    ADD CONSTRAINT ical_feeds_student_kind CHECK (student_id IS NULL OR kind = 'STUDENT');

CREATE FUNCTION ical_feeds_follow_account() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE ical_feeds SET user_id = NEW.user_id, student_id = NULL WHERE student_id = NEW.student_id;
    RETURN NEW;
END $$;
CREATE TRIGGER ical_feeds_follow_account AFTER UPDATE OF user_id ON students
    FOR EACH ROW WHEN (OLD.user_id IS NULL AND NEW.user_id IS NOT NULL) EXECUTE FUNCTION ical_feeds_follow_account();
