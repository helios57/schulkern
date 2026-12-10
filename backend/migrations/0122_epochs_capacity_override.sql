-- 0122_epochs_capacity_override: the reason for a maximum below the confirmed students of a released offering
-- (the soft rule CAPACITY, slice 2D.2; UJ-14.E13) is kept apart from the reason it was released over
-- TEACHER_BUSY or ROOM_BUSY (override_reason, slice 2A.6), so that ending one never ends the other. The
-- capacity mark shows while the confirmed students are more than the maximum. The previous binary neither
-- reads nor writes the columns; during a rolling update it stores a capacity reason in override_reason as
-- before, which then reads as a release override.
ALTER TABLE module_offerings
    ADD COLUMN capacity_override_reason text        CHECK (capacity_override_reason <> '' AND char_length(capacity_override_reason) <= 500),
    ADD COLUMN capacity_override_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN capacity_override_at     timestamptz;
