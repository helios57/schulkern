-- 0174_core_meal_lines_export: the history of the exports knows the lunch lines for the school's accounting (slice 3A.6;
-- REQ-TECH-SYS-011, REQ-CUST-OPS-004; UJ-03.E11; ADR-24, BillingSink). The previous binary writes the four kinds of before
-- (0130, 0169).
ALTER TABLE export_runs DROP CONSTRAINT export_runs_kind_check;
ALTER TABLE export_runs ADD CONSTRAINT export_runs_kind_check
    CHECK (kind IN ('PARTICIPANTS_CSV', 'PARTICIPANTS_PDF', 'ENROLMENTS_CSV', 'TEACHER_YEAR_CSV', 'MEAL_LINES_CSV'));
