-- 0220_epochs_coaching_windows_released: a time window that only ended coaching appointments name can be removed, moved to another weekday
-- or made a fixed block (feature epochs; REQ-CUST-ACAD-054, REQ-CUST-ACAD-006; DATA-MODEL §4). The settings refuse that while an
-- appointment still takes place in it; the ended ones keep weekday and time as their own, so the past stays as it was. A new start or
-- end on the same weekday is not seen here: which appointments have ended is business time, so plans.CoachingEffects.KeepPast
-- keeps their time with the day of the save. The previous binary refuses the change before it reaches the triggers.

CREATE FUNCTION coaching_appointments_release() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE coaching_appointments SET window_id = NULL, starts_at = OLD.starts_at, ends_at = OLD.ends_at WHERE window_id = OLD.time_window_id;
    RETURN OLD;
END $$;
CREATE TRIGGER coaching_appointments_release_removed BEFORE DELETE ON time_windows
    FOR EACH ROW EXECUTE FUNCTION coaching_appointments_release();
CREATE TRIGGER coaching_appointments_release_moved AFTER UPDATE OF weekday, kind ON time_windows
    FOR EACH ROW WHEN (NEW.weekday <> OLD.weekday OR (NEW.kind = 'FIXED' AND OLD.kind <> 'FIXED')) EXECUTE FUNCTION coaching_appointments_release();
