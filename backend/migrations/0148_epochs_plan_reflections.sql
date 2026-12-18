-- 0148_epochs_plan_reflections: the weekly and epoch reflection, the time log of a self module and the goal of an epoch plan (slice 2F.4,
-- feature epochs; REQ-CUST-ACAD-024, -025, -037; UJ-15.S32, S33, S35, E17, E18, E19). Three parts of one slice, one migration; the
-- previous binary neither reads nor writes them (the column has a default).
--
-- plan_reflections: per student and epoch one row for each school week (week_start is a Monday inside the epoch) and one for the epoch
-- itself (week_start NULL); the payload is a Protobuf (StoredPlanReflection) with the three answers. The epoch's end is checked by
-- the service, not the table.
CREATE TABLE plan_reflections (
    reflection_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id    uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    epoch_id      uuid        NOT NULL REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    week_start    date,
    payload       bytea       NOT NULL,
    updated_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at    timestamptz NOT NULL,
    row_version   bigint      NOT NULL DEFAULT 1,
    CHECK (week_start IS NULL OR extract(isodow FROM week_start) = 1),
    UNIQUE NULLS NOT DISTINCT (student_id, epoch_id, week_start)
);

COMMENT ON TABLE plan_reflections IS 'retention: ACADEMIC (the weekly and epoch reflection of a student)';

-- self_module_time_entries: the time a student logged for an approved self module (Zeiterfassung). The service keeps the date inside
-- the epoch and not after the business date, and the entries read-only once the completion of the self module is recorded.
CREATE TABLE self_module_time_entries (
    entry_id       uuid        PRIMARY KEY DEFAULT uuidv7(),
    self_module_id uuid        NOT NULL REFERENCES self_modules (self_module_id) ON DELETE CASCADE,
    worked_on      date        NOT NULL,
    minutes        smallint    NOT NULL CHECK (minutes BETWEEN 5 AND 600),
    note           text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    created_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL
);
CREATE INDEX self_module_time_entries_module ON self_module_time_entries (self_module_id, worked_on DESC, created_at DESC);

COMMENT ON TABLE self_module_time_entries IS 'retention: ACADEMIC (the time log of a self module)';

-- epoch_plans.my_goal: the goal of the student for the epoch (Mein Ziel), at most 200 characters, never printed.
ALTER TABLE epoch_plans ADD COLUMN my_goal text NOT NULL DEFAULT '' CHECK (char_length(my_goal) <= 200);
