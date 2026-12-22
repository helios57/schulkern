-- 0160_epochs_timetable_settings: whether students and guardians see the timetable of all offerings of an epoch (wish #356;
-- REQ-CUST-ACAD-059, REQ-CUST-GOV-024; UJ-17.S98, UJ-15.E57). A school setting of the feature epochs with one row at most; no row
-- is the default, they see it. The previous binary neither reads nor writes it.
CREATE TABLE epoch_timetable_settings (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    families boolean NOT NULL
);
COMMENT ON TABLE epoch_timetable_settings IS 'retention: NONE (a setting of the school)';
