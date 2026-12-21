-- 0154_epochs_coaching_appointments: the coaching appointments of a coach for her coachees (slice 2F.9d, feature epochs;
-- REQ-CUST-ACAD-054; UJ-16.S56, E46, E47, UJ-15.S49, E36; ADR-23, ADR-27, DATA-MODEL §4). The previous binary neither reads nor writes
-- the tables. Also: a window that becomes a fixed block loses its mark Coaching wählbar (leftover of 0153).

CREATE TABLE coaching_appointments (
    appointment_id  uuid        PRIMARY KEY DEFAULT uuidv7(),
    coach_user_id   uuid        NOT NULL REFERENCES users (user_id),
    grid_id         uuid        NOT NULL REFERENCES time_grids (time_grid_id),
    weekday         smallint    NOT NULL CHECK (weekday BETWEEN 1 AND 5),
    window_id       uuid        REFERENCES time_windows (time_window_id),
    starts_at       time,
    ends_at         time,
    repeat          text        NOT NULL CHECK (repeat IN ('WEEKLY', 'BIWEEKLY', 'ONCE')),
    first_day       date        NOT NULL,
    last_day        date,
    note            text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 120),
    override_reason text,
    created_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at      timestamptz NOT NULL,
    row_version     bigint      NOT NULL,
    CHECK ((window_id IS NOT NULL AND starts_at IS NULL AND ends_at IS NULL)
        OR (window_id IS NULL AND starts_at IS NOT NULL AND ends_at IS NOT NULL AND starts_at < ends_at)),
    CHECK (last_day IS NULL OR last_day >= first_day),
    CHECK (repeat <> 'ONCE' OR last_day = first_day)
);
CREATE INDEX coaching_appointments_coach ON coaching_appointments (coach_user_id, first_day);
COMMENT ON TABLE coaching_appointments IS 'retention: OPERATIONAL (deleted one year after the end of its school year)';

CREATE TABLE coaching_appointment_students (
    appointment_id uuid NOT NULL REFERENCES coaching_appointments (appointment_id) ON DELETE CASCADE,
    student_id     uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    PRIMARY KEY (appointment_id, student_id)
);
CREATE INDEX coaching_appointment_students_student ON coaching_appointment_students (student_id);
COMMENT ON TABLE coaching_appointment_students IS 'retention: OPERATIONAL with its appointment (the cascade)';

CREATE FUNCTION coaching_windows_prune() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM coaching_windows WHERE window_id = NEW.time_window_id;
    RETURN NULL;
END $$;
CREATE TRIGGER coaching_windows_prune AFTER UPDATE OF kind ON time_windows
    FOR EACH ROW WHEN (NEW.kind = 'FIXED' AND OLD.kind IS DISTINCT FROM NEW.kind) EXECUTE FUNCTION coaching_windows_prune();

-- An appointment whose last student row goes (the cascade of a deleted student) goes with it.
CREATE FUNCTION coaching_appointments_prune() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM coaching_appointments a WHERE a.appointment_id IN (SELECT appointment_id FROM gone)
        AND NOT EXISTS (SELECT 1 FROM coaching_appointment_students s WHERE s.appointment_id = a.appointment_id);
    RETURN NULL;
END $$;
CREATE TRIGGER coaching_appointments_prune AFTER DELETE ON coaching_appointment_students
    REFERENCING OLD TABLE AS gone FOR EACH STATEMENT EXECUTE FUNCTION coaching_appointments_prune();
