-- 0122_epochs_capacity_override: the reason for a maximum below the confirmed students of a released offering
-- (the soft rule CAPACITY, slice 2D.2; UJ-14.E13) is kept apart from the reason it was released over
-- TEACHER_BUSY or ROOM_BUSY (override_reason, slice 2A.6), so that ending one never ends the other. The
-- capacity mark shows while the confirmed students are more than the maximum. The previous binary neither
-- reads nor writes the columns; during a rolling update it stores a capacity reason in override_reason as
-- before, which then stays a release override (the new binary never clears override_reason on a change);
-- a maximum saved below the confirmed students in that short span keeps its *Ausnahme* mark.
ALTER TABLE module_offerings
    ADD COLUMN capacity_override_reason text        CHECK (capacity_override_reason <> '' AND char_length(capacity_override_reason) <= 500),
    ADD COLUMN capacity_override_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN capacity_override_at     timestamptz;

-- A capacity override stored by slice 2D.2 moves to the new columns. It is told from a release override by its
-- trail: slice 2D.2 wrote override_at and the audit entry OFFERING_CHANGED of the same instant and the same reason
-- with its override flag, while a release override has the entry OFFERING_RELEASED (and no OFFERING_CHANGED of that instant).
UPDATE module_offerings o
SET capacity_override_reason = o.override_reason, capacity_override_by = o.override_by, capacity_override_at = o.override_at,
    override_reason = NULL, override_by = NULL, override_at = NULL
WHERE o.override_reason IS NOT NULL
  AND EXISTS (SELECT 1 FROM admin_audit_log a
              WHERE a.action = 'OFFERING_CHANGED' AND a.related_id = o.offering_id
                AND a.at = o.override_at AND a.reason = o.override_reason AND a.override)
  AND NOT EXISTS (SELECT 1 FROM admin_audit_log a
                  WHERE a.action = 'OFFERING_RELEASED' AND a.related_id = o.offering_id
                    AND a.at = o.override_at AND a.reason = o.override_reason);
