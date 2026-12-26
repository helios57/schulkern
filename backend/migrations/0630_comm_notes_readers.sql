-- 0630_comm_notes_readers: who of the parents reads what is shared about a conference stays as it was when it was shared (feature comm;
-- REQ-CUST-COMM-028; UJ-04.E95; DATA-MODEL §3). The previous binary neither reads nor writes the column.

-- NULL: nothing is shared yet, so what the round says holds. true: only the household that was there reads it, false: every guardian who may confer.
ALTER TABLE conference_bookings ADD COLUMN notes_apart boolean;
UPDATE conference_bookings b SET notes_apart = c.separate_parents
FROM conference_slots s JOIN conference_series c USING (series_id)
WHERE s.slot_id = b.slot_id AND EXISTS (SELECT 1 FROM conference_notes n WHERE n.booking_id = b.booking_id AND n.shared_at IS NOT NULL);
