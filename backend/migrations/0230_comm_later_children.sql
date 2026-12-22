-- 0230_comm_later_children: an event that is still to come follows its audience (feature comm; REQ-CUST-COMM-001; UJ-04.S1, S41).

-- The day from which the child is no longer concerned: it left the school or, for an event, the group it was sent to. Its family still
-- reads what it received and is not told of anything any more.
ALTER TABLE announcement_students ADD COLUMN left_on date;
