-- 0275_core_report_facts: what a text about a child needs from her master data (REQ-CUST-GOV-046; UJ-02.S83, E95; slice 6B.2).
-- report_first_name: in reports the first name stands instead of sie/er, and the form of address goes; the sex of the statistics stays. NULL
-- means that nobody ever decided about the tick: it reads as unticked, and only then a roster file may set it.
-- entered_on: the day the child came to the school; NULL is unknown and never guessed.
-- Both columns are nullable, so the previous binary reads and writes the table as before.
ALTER TABLE students
    ADD COLUMN report_first_name boolean,
    ADD COLUMN entered_on        date    CHECK (entered_on >= DATE '1950-01-01');
