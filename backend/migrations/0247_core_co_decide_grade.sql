-- Slice 6A.1 (REQ-CUST-GOV-004, REQ-CUST-GOV-024): the grade from which a student decides about her health data herself and, with the slice of
-- Microsoft 365, co-decides on that. The default is OS 7 (grade 9), like the login grade.
ALTER TABLE school_settings
    ADD COLUMN co_decide_grade smallint NOT NULL DEFAULT 9 CHECK (co_decide_grade BETWEEN 0 AND 12);
