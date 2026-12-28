-- 0648_health_diagnosis_retention: the diagnoses of a child go one year after she left, unless the school sets another time (head of the partner school,
-- 2026-12-28, issue 547; REQ-CUST-GOV-072; UJ-06.S88; DATA-MODEL §4). A school that has already chosen, also that nothing is deleted, keeps its choice.
-- The previous binary reads and writes the column as before.
ALTER TABLE diagnosis_settings ALTER COLUMN retention_years SET DEFAULT 1;
UPDATE diagnosis_settings SET retention_years = 1 WHERE retention_years IS NULL AND row_version = 1;
COMMENT ON TABLE student_diagnoses IS 'retention: HEALTH (after a child left as long as diagnosis_settings says, one year by default; NULL there: until somebody deletes it)';
