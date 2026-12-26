-- 0591_comm_care_notes: the school's setting *Betreuungspersonen einer Stufe lesen die Gesprächsnotizen ihrer Stufe* (feature comm, slice 9B.45;
-- REQ-CUST-COMM-028; UJ-04.E96; DATA-MODEL §3). Off, the care reads the notes of the conferences she was at and the short talks she wrote herself.
ALTER TABLE comm_settings ADD COLUMN care_notes boolean NOT NULL DEFAULT false;
