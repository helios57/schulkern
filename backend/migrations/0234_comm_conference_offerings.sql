-- 0234_comm_conference_offerings: the offerings that brought a child into a series of conferences (feature comm, slice 8A.6;
-- REQ-CUST-COMM-006): a child who leaves an offering that goes on frees its slot, one whose offering is over keeps it.
ALTER TABLE conference_series_students ADD COLUMN offerings uuid[] NOT NULL DEFAULT '{}';
