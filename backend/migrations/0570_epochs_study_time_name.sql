-- 0570_epochs_study_time_name: the school's own name of the Modulform Blockzeit (issue #517; REQ-CUST-ACAD-039; UJ-17.S182), the same in
-- every language; empty is the built-in name of each language. The previous binary neither reads nor writes it: its save of the other setting
-- keeps the name, and a new row of its own takes the default.
ALTER TABLE epoch_timetable_settings
    ADD COLUMN study_time_name text NOT NULL DEFAULT '' CHECK (char_length(study_time_name) <= 30),
    ALTER COLUMN families SET DEFAULT true;
