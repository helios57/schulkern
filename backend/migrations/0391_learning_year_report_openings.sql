-- 0391_learning_year_report_openings: an edited opening sentence remembers what it would have been (feature learning, slice 6B.4;
-- REQ-CUST-ACAD-072; UJ-02.E81): when the enrolments change later, the new sentence is proposed beside it. The previous binary never writes
-- the column.

ALTER TABLE year_report_fields ADD COLUMN auto_text text CHECK (char_length(auto_text) <= 12000);
